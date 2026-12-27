package core

import (
	"context"
	"fmt"
	"strings"
	"time"

	"nexusbridge/internal/qbittorrent"
)

// manualTorrentFiles 解析实际下载数据，排除填充文件并保留元数据中的原始位置。
func (a *App) manualTorrentFiles(ctx context.Context, t Torrent) ([]byte, qbittorrent.TorrentMetadata, []QBFile, error) {
	data, _, err := a.loadOrFetchTorrentFile(ctx, t)
	if err != nil {
		return nil, qbittorrent.TorrentMetadata{}, nil, err
	}
	meta, err := qbittorrent.ParseTorrentMetadata(data)
	if err != nil {
		return nil, meta, nil, err
	}
	if meta.Hashes.V1 == "" {
		return nil, meta, nil, fmt.Errorf("暂不支持仅含 v2 哈希的下载")
	}
	var files []QBFile
	for i, f := range meta.Files {
		if f.Padding {
			continue
		}
		files = append(files, qbFile(qbittorrent.TorrentContent{Index: i, Name: f.Path, Size: f.Size, Priority: 1}))
	}
	if len(files) == 0 {
		return nil, meta, nil, fmt.Errorf("种子没有可选择的文件")
	}
	return data, meta, files, nil
}

// mapManualSelection 依据路径及大小核对实际索引，兼容 qB 添加或省略顶层目录。
func mapManualSelection(files []qbittorrent.TorrentContent, meta qbittorrent.TorrentMetadata, selected map[int]bool) (map[int]int, error) {
	for _, prefix := range []string{"", meta.Name + "/"} {
		paths := map[string]int{}
		for i, f := range meta.Files {
			if !f.Padding {
				paths[prefix+f.Path] = i
			}
		}
		if len(paths) != len(files) {
			continue
		}
		desired := map[int]int{}
		for _, file := range files {
			i, ok := paths[file.Name]
			if !ok || meta.Files[i].Size != file.Size {
				break
			}
			delete(paths, file.Name)
			desired[file.Index] = 0
			if selected[i] {
				desired[file.Index] = 1
			}
		}
		if len(paths) == 0 && len(desired) == len(files) {
			return desired, nil
		}
	}
	return nil, fmt.Errorf("qB 文件清单与预览不一致，未启动任务")
}

// PreviewTorrentDownload 返回站点原始标题和种子文件清单。
func (a *App) PreviewTorrentDownload(ctx context.Context, req ManualDownloadRequest) (DownloadPreview, error) {
	t, err := a.getTorrent(ctx, req.SiteID, req.TorrentID)
	if err != nil {
		return DownloadPreview{}, err
	}
	_, meta, files, err := a.manualTorrentFiles(ctx, t)
	if err != nil {
		return DownloadPreview{}, err
	}
	return DownloadPreview{
		SiteID: t.SiteID, TorrentID: t.ID, OriginalTitle: t.Title,
		InfoHash: meta.Hashes.V1, Files: files,
	}, nil
}

// SendTorrentDownload 按哈希向 qB 添加种子，已有任务保留原来的文件选择。
func (a *App) SendTorrentDownload(ctx context.Context, req ManualDownloadRequest) (DownloadResult, error) {
	t, err := a.getTorrent(ctx, req.SiteID, req.TorrentID)
	if err != nil {
		return DownloadResult{}, err
	}
	data, meta, files, err := a.manualTorrentFiles(ctx, t)
	if err != nil {
		return DownloadResult{}, err
	}
	hash := meta.Hashes.V1
	// 仅空请求沿用直接下载全部文件的行为。传入选择时必须验证预览和每个文件。
	selectFiles := req.Files != nil || req.InfoHash != "" || req.Paused || req.Category != "" || req.SavePath != ""
	selected := map[int]bool{}
	if selectFiles {
		if req.InfoHash != hash || len(req.Files) == 0 {
			return DownloadResult{}, fmt.Errorf("种子已变化或未选择文件，请重新预览")
		}
		for _, c := range req.Files {
			if c.Index == nil || *c.Index < 0 || *c.Index >= len(meta.Files) {
				return DownloadResult{}, fmt.Errorf("无效的文件索引")
			}
			i := *c.Index
			f := meta.Files[i]
			if selected[i] || f.Padding || f.Path != c.Name || f.Size != c.Size {
				return DownloadResult{}, fmt.Errorf("文件与预览不一致")
			}
			selected[i] = true
		}
	}
	qb, err := a.qbClient(ctx)
	if err != nil {
		return DownloadResult{}, err
	}
	lock := a.hashMutex(hash)
	if err = lock.Lock(ctx); err != nil {
		return DownloadResult{}, err
	}
	defer lock.Unlock()
	cfg := a.effectiveQBConfig(ctx)
	opts := qbittorrent.AddOptions{
		Name: torrentFileName(t), Data: data,
		Category: firstNonEmpty(strings.TrimSpace(req.Category), cfg.Category),
		SavePath: strings.TrimSpace(req.SavePath), Tags: cfg.Tags,
		Paused: selectFiles,
	}
	defer a.invalidateQBPoll(hash)
	a.qbOwnershipMu.RLock()
	added, err := qb.AddTorrentFileVerifiedResult(ctx, opts)
	if err == nil && added.Added && added.Torrent.AddedOn == 0 {
		added.Torrent, err = waitManualTorrentAdded(ctx, qb, hash)
	}
	a.qbOwnershipMu.RUnlock()
	if err != nil {
		return DownloadResult{}, err
	}

	result := DownloadResult{QBHash: hash, Status: "sent"}
	if !added.Added {
		result.Status = "exists"
	} else if selectFiles {
		a.invalidateQBFileIndex(hash)
		original := added.Torrent
		if _, err = waitRecoveryTorrentStopped(ctx, qb, hash, original.AddedOn); err != nil {
			if _, checkErr := recoveryTorrent(ctx, qb, hash, original.AddedOn); checkErr != nil {
				return DownloadResult{}, checkErr
			}
			if stopErr := qb.StopTorrents(ctx, []string{hash}); stopErr != nil {
				return DownloadResult{}, fmt.Errorf("已添加，无法确认停止，请立即检查 qB：%w", stopErr)
			}
			if _, err = waitRecoveryTorrentStopped(ctx, qb, hash, original.AddedOn); err != nil {
				return DownloadResult{}, err
			}
		}
		contents, err := waitRecoveryTorrentContents(ctx, qb, hash, original.AddedOn)
		if err != nil {
			return DownloadResult{}, fmt.Errorf("已添加并停止，读取文件失败：%w", err)
		}
		desired, err := mapManualSelection(contents, meta, selected)
		if err != nil || len(desired) != len(files) {
			return DownloadResult{}, fmt.Errorf("已添加并停止，qB 文件清单与预览不符，请在文件管理中检查")
		}
		if err = applyFilePriorities(ctx, qb, hash, contents, desired); err != nil {
			return DownloadResult{}, fmt.Errorf("已添加并停止：%w", err)
		}
		if !req.Paused {
			if err = qb.StartTorrents(ctx, []string{hash}); err != nil {
				return DownloadResult{}, fmt.Errorf("已保存选择，启动失败：%w", err)
			}
		}
	}
	_, _ = a.refreshTorrentQBSnapshot(ctx, t, false)
	return result, nil
}

// waitManualTorrentAdded 等待只返回哈希的手动添加请求首次出现在 qB 清单中。
func waitManualTorrentAdded(ctx context.Context, qb *qbittorrent.Client, hash string) (qbittorrent.TorrentInfo, error) {
	for attempt := 0; attempt < 10; attempt++ {
		if attempt > 0 {
			if err := waitRecoveryPoll(ctx, 200*time.Millisecond); err != nil {
				return qbittorrent.TorrentInfo{}, err
			}
		}
		torrent, found, err := qb.FindTorrentByHash(ctx, hash)
		if err != nil {
			return qbittorrent.TorrentInfo{}, err
		}
		if found && torrent.AddedOn != 0 {
			return torrent, nil
		}
	}
	return qbittorrent.TorrentInfo{}, fmt.Errorf("已提交添加请求，尚无法确认 qB 任务身份")
}
