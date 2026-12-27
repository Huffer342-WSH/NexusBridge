package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nexusbridge/internal/qbittorrent"
)

const (
	qbFileSnapshotTTL = 15 * time.Second
	qbFileContentTTL  = 5 * time.Minute
	qbFileWorkers     = 8
)

type qbFileReadMode int

const (
	qbFileSync qbFileReadMode = iota
	qbFileCached
	qbFileScan
)

// qbFileIndex 只属于当前 App。构建期间旧快照仍可读，文件缓存由唯一的构建协程持有。
type qbFileIndex struct {
	mu                  sync.Mutex
	snapshot            *qbFileSnapshot
	cache               map[string]qbFileContent
	running             chan struct{}
	forced              bool
	invalid             map[string]bool
	reset               bool
	configGen, writeGen uint64
}

type qbFileFingerprint struct {
	savePath, contentPath, name   string
	totalSize, completed, addedOn int64
	progress                      float64
}

type qbFileContent struct {
	fingerprint qbFileFingerprint
	cachedAt    time.Time
	paths       []string
}

// qbFileSnapshot 发布后只读，删除保护始终独立查询实时清单。
type qbFileSnapshot struct {
	tasksByHash               map[string]FileQBTask
	fileToHashes, dirToHashes map[string][]string
	managedFiles              map[string]struct{}
	syncedAt                  time.Time
	writeGen                  uint64
	connected                 bool
	qbError                   string
}

func (idx *qbFileIndex) wait() {
	idx.mu.Lock()
	done := idx.running
	idx.mu.Unlock()
	if done != nil {
		<-done
	}
}

// resetQBFileIndex 切换 qB 配置时丢弃旧实例的归属和清单。
func (a *App) resetQBFileIndex() {
	idx := &a.qbFiles
	idx.mu.Lock()
	idx.configGen++
	idx.snapshot, idx.cache = nil, nil
	idx.reset = true
	idx.mu.Unlock()
}

// invalidateQBFileIndex 保留旧归属供异步浏览，未指定哈希时让所有清单失效。
func (a *App) invalidateQBFileIndex(hashes ...string) {
	idx := &a.qbFiles
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.running == nil && idx.snapshot == nil {
		return
	}
	idx.writeGen++
	if len(hashes) == 0 {
		idx.reset = true
		return
	}
	if idx.invalid == nil {
		idx.invalid = make(map[string]bool)
	}
	for _, hash := range hashes {
		idx.invalid[strings.ToLower(strings.TrimSpace(hash))] = true
	}
}

// qbFileOwnership 让浏览和扫描共享同一轮刷新。扫描总是核对任务列表，强制刷新还会重读清单。
func (a *App) qbFileOwnership(ctx context.Context, mode qbFileReadMode, force bool) (*qbFileSnapshot, bool, error) {
	idx := &a.qbFiles
	idx.mu.Lock()
	// 只等待覆盖请求到达前写入的快照。后续写入由下一次请求补齐。
	if force && (idx.running == nil || !idx.forced) {
		idx.reset = true
		idx.forced = true
		idx.writeGen++
	}
	required := idx.writeGen
	for {
		if err := a.ctx.Err(); err != nil {
			idx.mu.Unlock()
			return nil, false, err
		}
		snap := idx.snapshot
		if idx.running == nil && !force && mode != qbFileScan &&
			!idx.reset && len(idx.invalid) == 0 && snap != nil && time.Since(snap.syncedAt) < qbFileSnapshotTTL {
			idx.mu.Unlock()
			return snap, false, nil
		}
		if idx.running == nil {
			idx.running = make(chan struct{})
			idx.forced = force || idx.reset || idx.cache == nil
			go a.refreshQBFileIndex()
		}
		done := idx.running
		idx.mu.Unlock()
		if mode == qbFileCached {
			return snap, true, nil
		}
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-done:
			idx.mu.Lock()
			if snap := idx.snapshot; snap != nil && snap.writeGen >= required && a.ctx.Err() == nil {
				idx.mu.Unlock()
				return snap, false, nil
			}
			mode, force = qbFileSync, false
		}
	}
}

func (a *App) refreshQBFileIndex() {
	idx := &a.qbFiles
	idx.mu.Lock()
	configGen, writeGen := idx.configGen, idx.writeGen
	cache := idx.cache
	if idx.reset {
		cache = nil
	}
	for hash := range idx.invalid {
		delete(cache, hash)
	}
	idx.reset, idx.invalid = false, nil
	idx.mu.Unlock()

	snap, next := a.buildQBFileSnapshot(a.ctx, cache)
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.configGen == configGen {
		snap.writeGen = writeGen
		idx.snapshot, idx.cache = snap, next
	}
	// 新写入留下的 invalid/reset 不在本轮清除，旧实例的结果永不发布。
	close(idx.running)
	idx.running = nil
}

func (a *App) buildQBFileSnapshot(ctx context.Context, cache map[string]qbFileContent) (*qbFileSnapshot, map[string]qbFileContent) {
	qb, err := a.qbClient(ctx)
	var tasks []qbittorrent.TorrentInfo
	if err == nil {
		tasks, err = qb.ListTorrents(ctx)
	}
	if err != nil {
		return &qbFileSnapshot{syncedAt: time.Now(), qbError: err.Error()}, cache
	}
	snap := &qbFileSnapshot{
		tasksByHash:  make(map[string]FileQBTask, len(tasks)),
		fileToHashes: make(map[string][]string),
		dirToHashes:  make(map[string][]string),
		managedFiles: make(map[string]struct{}),
	}
	type job struct {
		task    FileQBTask
		content qbFileContent
		err     error
	}
	jobs := make([]job, 0, len(tasks))
	missing := make(chan int, len(tasks))
	for _, t := range tasks {
		hash := strings.ToLower(strings.TrimSpace(t.Hash))
		if _, ok := snap.tasksByHash[hash]; ok {
			continue
		}
		task := FileQBTask{Hash: hash, Name: t.Name, State: t.State, Category: t.Category, SavePath: t.SavePath, ContentPath: t.ContentPath}
		snap.tasksByHash[hash] = task
		fp := qbFileFingerprint{t.SavePath, t.ContentPath, t.Name, t.TotalSize, t.Completed, t.AddedOn, t.Progress}
		entry, ok := cache[hash]
		if !ok || entry.fingerprint != fp || time.Since(entry.cachedAt) >= qbFileContentTTL {
			entry = qbFileContent{fingerprint: fp}
			missing <- len(jobs)
		}
		jobs = append(jobs, job{task: task, content: entry})
	}
	close(missing)
	var workers sync.WaitGroup
	for range min(qbFileWorkers, len(missing)) {
		workers.Go(func() {
			for i := range missing {
				if ctx.Err() != nil {
					return
				}
				j := &jobs[i]
				j.content.paths, j.err = readQBFilePaths(ctx, qb, j.task)
				j.content.cachedAt = time.Now()
			}
		})
	}
	workers.Wait()
	next := make(map[string]qbFileContent, len(jobs))
	for _, j := range jobs {
		if j.err != nil {
			if snap.qbError == "" {
				snap.qbError = fmt.Sprintf("无法读取 qB 任务 %s 的文件清单: %v", j.task.Hash, j.err)
			}
			continue
		}
		hash := j.task.Hash
		next[hash] = j.content
		for _, path := range j.content.paths {
			if !appendQBHash(snap.fileToHashes, path, hash) {
				continue
			}
			snap.managedFiles[path] = struct{}{}
			for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
				if !appendQBHash(snap.dirToHashes, dir, hash) {
					break
				}
			}
		}
	}
	snap.syncedAt = time.Now()
	snap.connected = snap.qbError == ""
	return snap, next
}

// appendQBHash 按任务连续写入，已收录的目录及其祖先无需再次遍历。
func appendQBHash(index map[string][]string, path, hash string) bool {
	hashes := index[path]
	if len(hashes) > 0 && hashes[len(hashes)-1] == hash {
		return false
	}
	index[path] = append(hashes, hash)
	return true
}

func readQBFilePaths(ctx context.Context, qb *qbittorrent.Client, task FileQBTask) ([]string, error) {
	files, err := qb.GetTorrentContents(ctx, task.Hash, nil)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("qB 任务文件清单为空或尚未就绪")
	}
	paths := make([]string, 0, len(files))
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rel := filepath.FromSlash(f.Name)
		if !filepath.IsLocal(rel) || rel == "." || filepath.Clean(rel) != rel {
			return nil, fmt.Errorf("qB 任务文件路径无效")
		}
		path, err := resolveQBPath(filepath.Join(task.SavePath, rel))
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Mode().IsRegular() {
			paths = append(paths, normalizedFilesystemPath(path))
		}
	}
	return paths, nil
}
