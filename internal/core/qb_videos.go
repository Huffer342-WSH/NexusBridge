package core

import (
	"context"
	"maps"
	"strings"
	"sync"
	"time"

	"nexusbridge/internal/qbittorrent"
	"nexusbridge/internal/storage"
)

// qbVideoCache 缓存 qB 返回的视频文件清单。路径和完整性在每次使用时重新核验。
type qbVideoCache struct {
	mu     sync.Mutex
	client *qbittorrent.Client
	files  map[string]qbVideoEntry
}

type qbVideoEntry struct {
	videos                      []qbittorrent.TorrentContent
	hasPicture                  bool
	savePath, contentPath, name string
	completed, addedOn          int64
	progress                    float64
	checked                     time.Time
}

func (entry qbVideoEntry) valid(task qbittorrent.TorrentInfo) bool {
	return time.Since(entry.checked) < time.Minute && entry.savePath == task.SavePath && entry.contentPath == task.ContentPath &&
		entry.name == task.Name && entry.completed == task.Completed && entry.progress == task.Progress && entry.addedOn == task.AddedOn
}

// videoFiles 合并同一批次的读取请求，限制并发，失败项目下次访问时重试。
func (c *qbVideoCache) videoFiles(ctx context.Context, client *qbittorrent.Client, tasks []qbittorrent.TorrentInfo, refresh bool) map[string]qbVideoEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != client || refresh {
		c.client, c.files = client, make(map[string]qbVideoEntry)
	}
	next := make(map[string]qbVideoEntry, len(tasks))
	type result struct {
		hash  string
		entry qbVideoEntry
	}
	missing := make([]qbittorrent.TorrentInfo, 0)
	for _, task := range tasks {
		if entry, ok := c.files[task.Hash]; ok && entry.valid(task) {
			next[task.Hash] = entry
		} else {
			missing = append(missing, task)
		}
	}
	if len(missing) > 0 {
		work := make(chan qbittorrent.TorrentInfo, len(missing))
		out := make(chan result, len(missing))
		for _, task := range missing {
			work <- task
		}
		close(work)
		var group sync.WaitGroup
		for range min(6, len(missing)) {
			group.Go(func() {
				for task := range work {
					if ctx.Err() != nil {
						return
					}
					files, err := client.GetTorrentContents(ctx, task.Hash, nil)
					if err != nil {
						continue
					}
					entry := qbVideoEntry{savePath: task.SavePath, contentPath: task.ContentPath, name: task.Name,
						completed: task.Completed, addedOn: task.AddedOn, progress: task.Progress, checked: time.Now()}
					for _, file := range files {
						switch kind, _, _ := playbackMediaType(file.Name); kind {
						case PlaybackMediaVideo:
							entry.videos = append(entry.videos, file)
						case PlaybackMediaImage:
							if file.Progress >= 1 && file.Size > 0 && file.Size <= maxCoverSourceBytes {
								entry.hasPicture = true
							}
						}
					}
					out <- result{task.Hash, entry}
				}
			})
		}
		group.Wait()
		close(out)
		for item := range out {
			next[item.hash] = item.entry
		}
	}
	c.files = maps.Clone(next)
	return next
}

// unmatchedQBVideos 只为全部站点的时间线补充未关联视频，qB 不可用时保留站点结果。
func (a *App) unmatchedQBVideos(ctx context.Context, q TorrentQuery) (map[string]Torrent, string) {
	if !q.IncludeQBVideos || q.SiteID != "" || q.QBTask == "absent" || q.QBProgress == "incomplete" ||
		q.SortBy != "published_at" || q.SortDirection != "desc" {
		return nil, ""
	}
	qb, err := a.qbClient(ctx)
	if err != nil {
		return nil, ""
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	tasks, err := qb.ListTorrentsWithOptions(ctx, qbittorrent.TorrentListOptions{Filter: "completed"})
	if err != nil {
		return nil, "无法读取 qB 已完成任务，当前仅显示站点结果。"
	}
	known, err := a.store.VideoSitesByHash(ctx)
	if err != nil {
		return nil, "无法核对站点种子，当前仅显示站点结果。"
	}
	var candidates []qbittorrent.TorrentInfo
	for _, task := range tasks {
		hash, err := normalizeQBTorrentHash(task.Hash)
		if err != nil || known[hash].SiteID != "" || task.Progress < 1 || task.State == "missingFiles" || task.State == "error" {
			continue
		}
		task.Hash = hash
		candidates = append(candidates, task)
	}
	files := a.qbVideos.videoFiles(ctx, qb, candidates, false)
	result := map[string]Torrent{}
	warning := ""
	search := strings.ToLower(strings.TrimSpace(q.Search))
	for _, task := range candidates {
		hash := task.Hash
		entry, ok := files[hash]
		if !ok {
			warning = "部分 qB 文件清单读取失败，请稍后刷新。"
			continue
		}
		var best qbittorrent.TorrentContent
		for _, f := range entry.videos {
			if f.Progress < 1 || f.Size <= best.Size {
				continue
			}
			if _, info, err := resolvePlaybackFile(task.SavePath, f.Name); err == nil && info.Size() == f.Size {
				best = f
			}
		}
		if best.Name == "" || !strings.Contains(strings.ToLower(task.Name+" "+task.Category+" "+best.Name+" qBittorrent"), search) {
			continue
		}
		completed := task.CompletionOn
		if completed <= 0 {
			completed = task.AddedOn
		}
		at := time.Unix(completed, 0)
		status := statusFromQBTorrent(task, "qb", time.Now())
		result[hash] = Torrent{
			ID: hash, Title: task.Name, SizeBytes: task.Size, PublishedAt: &at, FirstSeenAt: at, LastSeenAt: at,
			QBStatus: &status, QBVideoFile: best.Name,
			QBThumbnail: qbCoverURL(hash, best.Index),
		}
	}
	return result, warning
}

// mediaPageRecords 在同一分页范围内保留站点记录与临时视频的相对位置。
func (a *App) mediaPageRecords(ctx context.Context, query storage.TorrentListQuery, videos map[string]Torrent) ([]storage.TorrentRecord, map[int]Torrent, int, error) {
	if len(videos) == 0 {
		records, total, err := a.store.ListTorrentPage(ctx, query)
		return records, nil, total, err
	}
	times := make(map[string]string, len(videos))
	for hash, video := range videos {
		times[hash] = video.PublishedAt.Format(time.DateTime)
	}
	keys, total, err := a.store.ListMediaKeys(ctx, query, times)
	if err != nil {
		return nil, nil, 0, err
	}
	siteKeys := make([]storage.TorrentKey, 0, len(keys))
	positions := make(map[int]Torrent)
	for i, key := range keys {
		if key.SiteID != "" {
			siteKeys = append(siteKeys, key)
		} else {
			positions[i] = videos[key.TorrentID]
		}
	}
	records, err := a.store.ListTorrentsByKeys(ctx, siteKeys)
	return records, positions, total, err
}
