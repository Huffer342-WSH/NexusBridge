package core

import (
	"context"
	"fmt"
	"strings"
	"time"

	"nexusbridge/internal/qbittorrent"
)

// QBFile 表示一个带有原始索引和路径的文件快照。
type QBFile struct {
	Index     int     `json:"index"`
	Name      string  `json:"name"`
	Size      int64   `json:"size"`
	Priority  int     `json:"priority"`
	Progress  float64 `json:"progress"`
	Video     bool    `json:"video"`
	Available bool    `json:"available"`
}

// QBFileList 表示单个任务的实时文件清单。
type QBFileList struct {
	Hash  string   `json:"hash"`
	Name  string   `json:"name"`
	State string   `json:"state"`
	Files []QBFile `json:"files"`
}

// QBFileChange 携带客户端看到的文件身份，防止索引变化时误操作。
type QBFileChange struct {
	Index    *int   `json:"index"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Priority *int   `json:"priority,omitempty"`
}

// QBFileRequest 指定优先级修改、重新下载或本地文件删除。
type QBFileRequest struct {
	Action string         `json:"action"`
	Files  []QBFileChange `json:"files"`
}

func qbFile(f qbittorrent.TorrentContent) QBFile {
	kind, _, _ := playbackMediaType(f.Name)
	return QBFile{Index: f.Index, Name: f.Name, Size: f.Size, Priority: f.Priority, Progress: f.Progress, Video: kind == PlaybackMediaVideo}
}

// QBFiles 返回包括未选择和非媒体文件在内的全部条目。
func (a *App) QBFiles(ctx context.Context, hash string) (QBFileList, error) {
	hash, err := normalizeQBTorrentHash(hash)
	if err != nil {
		return QBFileList{}, err
	}
	task, contents, err := a.playbackQBContents(ctx, hash)
	if err != nil {
		return QBFileList{}, err
	}
	list := QBFileList{Hash: hash, Name: task.Name, State: task.State, Files: make([]QBFile, 0, len(contents))}
	for _, f := range contents {
		item := qbFile(f)
		if f.Progress > 0 {
			_, _, err := resolvePlaybackFile(task.SavePath, f.Name)
			item.Available = err == nil
		}
		list.Files = append(list.Files, item)
	}
	return list, nil
}

func validateQBChanges(files []qbittorrent.TorrentContent, changes []QBFileChange, deleting bool) (map[int]int, error) {
	if len(changes) == 0 {
		return nil, fmt.Errorf("请选择文件")
	}
	byID := map[int]qbittorrent.TorrentContent{}
	for _, f := range files {
		byID[f.Index] = f
	}
	if len(byID) != len(files) {
		return nil, fmt.Errorf("qB 文件索引重复")
	}
	desired := make(map[int]int, len(changes))
	for _, change := range changes {
		if change.Index == nil || *change.Index < 0 {
			return nil, fmt.Errorf("缺少有效文件索引")
		}
		id := *change.Index
		f, ok := byID[id]
		if !ok || f.Name != change.Name || f.Size != change.Size {
			return nil, fmt.Errorf("文件清单已变化，请刷新后重试")
		}
		if _, ok := desired[id]; ok {
			return nil, fmt.Errorf("文件重复")
		}
		if deleting {
			desired[id] = 0
			continue
		}
		if change.Priority == nil {
			return nil, fmt.Errorf("未指定优先级")
		}
		switch *change.Priority {
		case 0, 1, 6, 7:
			desired[id] = *change.Priority
		default:
			return nil, fmt.Errorf("文件优先级无效")
		}
	}
	return desired, nil
}

// applyFilePriorities 先选中新文件再取消旧文件，按组写入并等待 qB 回读一致。
func applyFilePriorities(ctx context.Context, qb *qbittorrent.Client, hash string, files []qbittorrent.TorrentContent, desired map[int]int) error {
	groups := map[int][]int{}
	selected := 0
	for _, f := range files {
		p, ok := desired[f.Index]
		if !ok {
			p = f.Priority
		}
		if p != 0 {
			selected++
		}
		if p != f.Priority {
			groups[p] = append(groups[p], f.Index)
		}
	}
	if selected == 0 {
		return fmt.Errorf("至少保留一个下载文件；如需移除整个任务，请使用任务删除菜单")
	}
	for _, p := range []int{1, 6, 7, 0} {
		if len(groups[p]) > 0 {
			if err := qb.SetFilePriority(ctx, hash, groups[p], p); err != nil {
				return fmt.Errorf("优先级可能已部分更新，请刷新确认：%w", err)
			}
		}
	}
	for attempt := 0; attempt < 12; attempt++ {
		actual, err := qb.GetTorrentContents(ctx, hash, nil)
		if err != nil {
			return err
		}
		matched := 0
		for _, f := range actual {
			if p, ok := desired[f.Index]; ok && p == f.Priority {
				matched++
			}
		}
		if matched == len(desired) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return fmt.Errorf("qB 未确认全部文件优先级，请刷新后检查")
}

func qbStopped(state string) bool {
	s := strings.ToLower(state)
	return strings.HasPrefix(s, "paused") || strings.HasPrefix(s, "stopped")
}

// UpdateQBFiles 串行处理同一任务的写操作，完成后返回最新清单。
func (a *App) UpdateQBFiles(ctx context.Context, hash string, req QBFileRequest) (QBFileList, error) {
	hash, err := normalizeQBTorrentHash(hash)
	if err != nil {
		return QBFileList{}, err
	}
	lock := a.hashMutex(hash)
	if err = lock.Lock(ctx); err != nil {
		return QBFileList{}, err
	}
	defer lock.Unlock()
	qb, err := a.qbClient(ctx)
	if err != nil {
		return QBFileList{}, err
	}
	task, files, err := a.playbackQBContents(ctx, hash)
	if err != nil {
		return QBFileList{}, err
	}
	if recoveryTorrentChecking(task.State) || strings.EqualFold(task.State, "moving") {
		return QBFileList{}, fmt.Errorf("任务正在校验或移动，请稍后再试")
	}
	desired, err := validateQBChanges(files, req.Files, req.Action == "delete")
	if err != nil {
		return QBFileList{}, err
	}
	defer func() {
		a.invalidateQBPoll(hash)
		a.qbVideos.mu.Lock()
		delete(a.qbVideos.files, hash)
		a.qbVideos.mu.Unlock()
	}()
	switch req.Action {
	case "delete":
		err = a.deleteQBFiles(ctx, qb, task, files, req.Files, desired)
	case "priority", "download", "redownload":
		if req.Action != "priority" {
			for _, p := range desired {
				if p == 0 {
					return QBFileList{}, fmt.Errorf("下载优先级必须大于零")
				}
			}
		}
		err = applyFilePriorities(ctx, qb, hash, files, desired)
		if err == nil && req.Action == "redownload" {
			err = qb.RecheckTorrents(ctx, []string{hash})
		}
		if err == nil && req.Action != "priority" && qbStopped(task.State) {
			err = qb.StartTorrents(ctx, []string{hash})
		}
	default:
		err = fmt.Errorf("不支持的文件操作")
	}
	if err != nil {
		return QBFileList{}, err
	}
	return a.QBFiles(ctx, hash)
}
