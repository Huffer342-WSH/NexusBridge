package core

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"nexusbridge/internal/qbittorrent"
)

const (
	defaultRecoveryScanDepth = 1
	maxRecoveryScanDepth     = 5
	defaultRecoveryScanLimit = 200
	maxRecoveryScanLimit     = 500
)

// BrowseFiles 返回本机目录内容，并根据 qB 文件清单标记文件及目录的归属。
func (a *App) BrowseFiles(ctx context.Context, request FileBrowseRequest) (FileBrowseResult, error) {
	mode := qbFileSync
	switch request.QBMode {
	case "", "sync":
	case "cached":
		mode = qbFileCached
	default:
		return FileBrowseResult{}, fmt.Errorf("invalid qb_mode %q", request.QBMode)
	}
	result := FileBrowseResult{IsRoot: strings.TrimSpace(request.Path) == ""}
	var diskEntries []os.DirEntry
	if result.IsRoot {
		result.Entries = filesystemRootEntries()
	} else {
		target, err := filepath.Abs(strings.TrimSpace(request.Path))
		if err != nil {
			return FileBrowseResult{}, err
		}
		diskEntries, err = os.ReadDir(target)
		if err != nil {
			return FileBrowseResult{}, fmt.Errorf("read browse path: %w", err)
		}
		result.Path = target
		if parent := filepath.Dir(target); !sameFilesystemPath(parent, target) {
			result.Parent = parent
		}
		result.Entries = make([]FileEntry, 0, len(diskEntries))
	}
	var snap *qbFileSnapshot
	realRoot := result.Path
	if request.IncludeQB == nil || *request.IncludeQB {
		var err error
		snap, result.QBSyncing, err = a.qbFileOwnership(ctx, mode, request.RefreshQB)
		if err != nil {
			return FileBrowseResult{}, err
		}
		if snap != nil {
			result.QBConnected, result.QBError = snap.connected, snap.qbError
			if snap.connected {
				synced := snap.syncedAt
				result.QBSyncedAt = &synced
			}
			if result.IsRoot {
				for i := range result.Entries {
					snap.attach(&result.Entries[i], result.Entries[i].Path)
				}
			} else if len(snap.managedFiles) > 0 {
				realRoot, err = resolveQBPath(result.Path)
				if err != nil {
					result.QBConnected, result.QBError = false, err.Error()
					snap = nil
				}
			}
		}
	}
	for _, entry := range diskEntries {
		entryInfo, err := entry.Info()
		if err != nil {
			continue
		}
		item := FileEntry{
			Name: entry.Name(), Path: filepath.Join(result.Path, entry.Name()), IsDir: entry.IsDir(),
			Size: entryInfo.Size(), ModifiedAt: entryInfo.ModTime(), QBTasks: []FileQBTask{},
		}
		linked := entryInfo.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
		if linked {
			if info, err := os.Stat(item.Path); err == nil {
				item.IsDir = info.IsDir()
			}
		}
		if snap != nil && len(snap.managedFiles) > 0 {
			path := filepath.Join(realRoot, item.Name)
			if linked {
				path, _ = resolveQBPath(path)
			}
			snap.attach(&item, path)
		}
		if !item.IsDir {
			item.MediaType, _, _ = playbackMediaType(item.Name)
			if mediaUsesThumbnail(item.MediaType) && fileReadable(item.Path) {
				item.ThumbnailURL = localMediaThumbnailURL(item.Path, item.MediaType)
			}
		}
		result.Entries = append(result.Entries, item)
	}
	sortFileEntries(result.Entries)
	return result, nil
}

func (snap *qbFileSnapshot) attach(entry *FileEntry, path string) {
	key := normalizedFilesystemPath(path)
	hashes := snap.fileToHashes[key]
	if entry.IsDir {
		hashes = snap.dirToHashes[key]
	}
	for _, hash := range hashes {
		entry.QBTasks = append(entry.QBTasks, snap.tasksByHash[hash])
	}
}

// ScanRecoveryCandidates 递归预览不属于现有 qB 任务的文件和目录，不执行恢复。
func (a *App) ScanRecoveryCandidates(ctx context.Context, request RecoveryScanRequest) (RecoveryScanResult, error) {
	root, err := filepath.Abs(strings.TrimSpace(request.Path))
	if err != nil {
		return RecoveryScanResult{}, err
	}
	root = filepath.Clean(root)
	info, err := os.Stat(root)
	if err != nil {
		return RecoveryScanResult{}, fmt.Errorf("inspect recovery scan path: %w", err)
	}
	if !info.IsDir() {
		return RecoveryScanResult{}, fmt.Errorf("recovery scan path must be a directory")
	}
	maxDepth := request.MaxDepth
	if maxDepth <= 0 {
		maxDepth = defaultRecoveryScanDepth
	}
	if maxDepth > maxRecoveryScanDepth {
		return RecoveryScanResult{}, fmt.Errorf("recovery scan max_depth must not exceed %d", maxRecoveryScanDepth)
	}
	limit := request.Limit
	if limit <= 0 {
		limit = defaultRecoveryScanLimit
	}
	if limit > maxRecoveryScanLimit {
		return RecoveryScanResult{}, fmt.Errorf("recovery scan limit must not exceed %d", maxRecoveryScanLimit)
	}
	searchMode := strings.TrimSpace(request.SearchMode)
	if searchMode == "" {
		searchMode = RecoverySearchDatabase
	}
	searchMode, err = normalizeRecoverySearchMode(searchMode)
	if err != nil {
		return RecoveryScanResult{}, err
	}
	if err := a.checkRecoverySizeIndex(ctx, searchMode); err != nil {
		return RecoveryScanResult{}, err
	}
	snap, _, err := a.qbFileOwnership(ctx, qbFileScan, false)
	if err != nil {
		return RecoveryScanResult{}, err
	}
	if !snap.connected {
		return RecoveryScanResult{}, fmt.Errorf("无法核实 qB 文件归属: %s", snap.qbError)
	}
	result := RecoveryScanResult{Path: root, Items: []RecoveryScanItem{}}
	candidates, truncated, err := buildRecoveryScanCandidates(ctx, os.DirFS(root), root, maxDepth, limit, snap)
	if err != nil {
		return RecoveryScanResult{}, err
	}
	result.Truncated = truncated
	matchedDirectories := []string{}
	for _, candidate := range candidates {
		if filesystemPathManagedByRoots(candidate.target.Path, matchedDirectories) {
			continue
		}
		result.Evaluated++
		previewErr := candidate.err
		var preview RecoveryPreview
		if previewErr == nil {
			preview, previewErr = a.previewRecoveryWithIndex(ctx, RecoveryPreviewRequest{
				Path: candidate.target.Path, SiteIDs: request.SiteIDs, SearchMode: searchMode,
			}, *candidate.target, searchMode)
		}
		item := RecoveryScanItem{
			Path: candidate.target.Path, Name: candidate.target.SearchName,
			IsDir: !candidate.target.IsFile, Preview: preview,
		}
		switch {
		case previewErr != nil:
			item.Preview = candidate.target.preview(searchMode)
			item.Status, item.Reason = "error", previewErr.Error()
		case len(preview.Matches) == 1:
			item.Status = "matched"
			result.Matched++
		case len(preview.Matches) > 1:
			item.Status, item.Reason = "ambiguous", "multiple torrents match this path"
		default:
			item.Status, item.Reason = "none", "no torrent has the same complete file-size set"
			if reason := recoverySearchFailure(preview.SearchAttempts); reason != "" {
				item.Status, item.Reason = "error", reason
			}
		}
		result.Items = append(result.Items, item)
		if !candidate.target.IsFile && item.Status == "matched" {
			matchedDirectories = append(matchedDirectories, candidate.target.Path)
		}
	}
	return result, nil
}

type recoveryScanCandidate struct {
	target *recoveryTarget
	err    error
}

// buildRecoveryScanCandidates 按目录树遍历一次。已收录目录即使超过深度或数量上限也要收齐全部文件。
func buildRecoveryScanCandidates(ctx context.Context, disk fs.FS, root string, maxDepth, limit int, snap *qbFileSnapshot) ([]recoveryScanCandidate, bool, error) {
	realRoot, err := resolveQBPath(root)
	if err != nil {
		return nil, false, err
	}
	candidates := make([]recoveryScanCandidate, 0, limit)
	directoryTargets := map[string]*recoveryScanCandidate{}
	truncated := false
	err = fs.WalkDir(disk, ".", func(rel string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if rel == "." {
			return walkErr
		}
		depth := strings.Count(rel, "/") + 1
		path := filepath.Join(root, filepath.FromSlash(rel))
		key := normalizedFilesystemPath(filepath.Join(realRoot, filepath.FromSlash(rel)))
		var ancestors [maxRecoveryScanDepth]*recoveryScanCandidate
		parents := ancestors[:0]
		for parent := pathpkg.Dir(rel); parent != "."; parent = pathpkg.Dir(parent) {
			if c := directoryTargets[parent]; c != nil && c.err == nil {
				parents = append(parents, c)
			}
		}
		if walkErr != nil {
			// WalkDir 打开目录失败时会再次回调该目录，也要标记该目录本身。
			if own := directoryTargets[rel]; own != nil {
				own.err = walkErr
			}
			for _, c := range parents {
				c.err = walkErr
			}
			if len(parents) == 0 && directoryTargets[rel] == nil {
				return walkErr
			}
			return nil
		}
		if _, managed := snap.managedFiles[key]; managed {
			return nil
		}
		eligible := depth <= maxDepth && (!entry.IsDir() || len(snap.dirToHashes[key]) == 0)
		if eligible && len(candidates) >= limit {
			truncated = true
			eligible = false
		}
		if entry.IsDir() {
			if eligible {
				target := newRecoveryTarget(path, false)
				candidates = append(candidates, recoveryScanCandidate{target: &target})
				directoryTargets[rel] = &candidates[len(candidates)-1]
			} else if len(parents) == 0 && (len(candidates) >= limit || depth >= maxDepth) {
				if depth < maxDepth {
					truncated = true
				}
				return filepath.SkipDir
			}
			return nil
		}
		if !eligible && len(parents) == 0 {
			return nil
		}
		info, fileErr := recoveryFileInfo(entry, path)
		for _, c := range parents {
			c.err = fileErr
			if fileErr == nil {
				c.err = c.target.addDiskFile(path, info.Size())
			}
		}
		if eligible && fileErr == nil {
			target := newRecoveryTarget(path, true)
			err := target.addDiskFile(path, info.Size())
			candidates = append(candidates, recoveryScanCandidate{target: &target, err: err})
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return candidates, truncated, nil
}

// qbTorrentManagedRoot 返回 save_path 下属于任务的第一个文件或目录。
func qbTorrentManagedRoot(torrent qbittorrent.TorrentInfo) string {
	contentPath := normalizedFilesystemPath(torrent.ContentPath)
	savePath := normalizedFilesystemPath(torrent.SavePath)
	if contentPath == "" && savePath != "" && strings.TrimSpace(torrent.Name) != "" {
		contentPath = normalizedFilesystemPath(filepath.Join(savePath, filepath.FromSlash(torrent.Name)))
	}
	if contentPath == "" || savePath == "" || contentPath == savePath {
		return contentPath
	}
	relative, err := filepath.Rel(savePath, contentPath)
	if err != nil || relative == "." || filepath.IsAbs(relative) || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return contentPath
	}
	firstPart := strings.Split(filepath.Clean(relative), string(filepath.Separator))[0]
	if firstPart == "" || firstPart == "." || firstPart == ".." {
		return contentPath
	}
	return normalizedFilesystemPath(filepath.Join(savePath, firstPart))
}

func filesystemPathManagedByRoots(path string, roots []string) bool {
	path = normalizedFilesystemPath(path)
	for _, root := range roots {
		if filesystemPathWithinRoot(path, root) {
			return true
		}
	}
	return false
}

func filesystemPathWithinRoot(path, root string) bool {
	if path == "" || root == "" {
		return false
	}
	relative, err := filepath.Rel(root, path)
	return err == nil && !filepath.IsAbs(relative) && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func filesystemRootEntries() []FileEntry {
	entries := []FileEntry{}
	if runtime.GOOS == "windows" {
		for letter := 'A'; letter <= 'Z'; letter++ {
			path := string(letter) + `:\`
			if info, err := os.Stat(path); err == nil && info.IsDir() {
				entries = append(entries, FileEntry{Name: path, Path: path, IsDir: true, QBTasks: []FileQBTask{}})
			}
		}
		return entries
	}
	return []FileEntry{{Name: "/", Path: "/", IsDir: true, QBTasks: []FileQBTask{}}}
}

func sortFileEntries(entries []FileEntry) {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
}

func normalizedFilesystemPath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	abs, err := filepath.Abs(value)
	if err == nil {
		value = abs
	}
	value = filepath.Clean(value)
	if runtime.GOOS == "windows" {
		value = strings.ToLower(value)
	}
	return value
}

func sameFilesystemPath(left, right string) bool {
	return normalizedFilesystemPath(left) == normalizedFilesystemPath(right)
}
