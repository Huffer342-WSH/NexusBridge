package core

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"nexusbridge/internal/qbittorrent"
)

// ErrInvalidVideoQuery 表示独立视频页的查询参数无效。
var ErrInvalidVideoQuery = errors.New("invalid video query")

// VideoQuery 是独立视频页的查询条件。来源筛选与排序都在规范路径去重之后执行。
type VideoQuery struct {
	Source  string
	Search  string
	Sort    string
	Offset  int
	Limit   int
	Refresh bool
}

// Video 表示一份实际可用的视频文件，可同时归属媒体库和一个 qB 任务。
type Video struct {
	Path         string           `json:"path"`
	Name         string           `json:"name"`
	Size         int64            `json:"size"`
	ModifiedAt   time.Time        `json:"modified_at"`
	Source       string           `json:"source"`
	CoverURL     string           `json:"cover_url"`
	ThumbnailURL string           `json:"thumbnail_url,omitempty"`
	LibraryID    string           `json:"library_id,omitempty"`
	LibraryName  string           `json:"library_name,omitempty"`
	LibraryKind  MediaLibraryKind `json:"library_kind,omitempty"`
	SiteID       string           `json:"site_id,omitempty"`
	TorrentID    string           `json:"torrent_id,omitempty"`
	TorrentTitle string           `json:"torrent_title,omitempty"`
	QBHash       string           `json:"qb_hash,omitempty"`
	QBName       string           `json:"qb_name,omitempty"`
	QBFile       string           `json:"qb_file,omitempty"`
}

// VideoPage 返回按文件计数的视频页及可能的 qB 读取告警。
type VideoPage struct {
	Items   []Video `json:"items"`
	Offset  int     `json:"offset"`
	Limit   int     `json:"limit"`
	Total   int     `json:"total"`
	Warning string  `json:"warning,omitempty"`
}

// ListVideos 合并媒体库扫描缓存和 qB 已完成的实际文件，不触发站点抓取或目录扫描。
func (a *App) ListVideos(ctx context.Context, query VideoQuery) (VideoPage, error) {
	if query.Offset < 0 || query.Limit < 0 || query.Limit > 100 {
		return VideoPage{}, fmt.Errorf("%w: pagination", ErrInvalidVideoQuery)
	}
	if query.Limit == 0 {
		query.Limit = 24
	}
	switch query.Source {
	case "", "all", "qb", "site", "qb_only", "local":
	default:
		return VideoPage{}, fmt.Errorf("%w: source", ErrInvalidVideoQuery)
	}
	switch query.Sort {
	case "", "time-desc", "time-asc", "name-asc", "name-desc", "size-desc", "size-asc":
	default:
		return VideoPage{}, fmt.Errorf("%w: sort", ErrInvalidVideoQuery)
	}
	libraries, err := a.store.ListMediaLibraries(ctx)
	if err != nil {
		return VideoPage{}, err
	}
	byPath := map[string]Video{}
	for _, lib := range libraries {
		if err := ctx.Err(); err != nil {
			return VideoPage{}, err
		}
		for _, f := range mediaLibraryWithoutChildVideos(lib, libraries).Videos {
			if err := ctx.Err(); err != nil {
				return VideoPage{}, err
			}
			if !f.Available {
				continue
			}
			if kind, _, _ := playbackMediaType(f.Name); kind != PlaybackMediaVideo {
				continue
			}
			resolved, info, err := resolvePlaybackFile(f.DirectoryPath, filepath.ToSlash(f.RelativePath))
			if err != nil || info.Size() == 0 {
				continue
			}
			key := normalizedFilesystemPath(resolved)
			// 同一文件出现在多个库时优先保留剧集的选集上下文。
			if old, ok := byPath[key]; ok && (old.LibraryKind == MediaLibrarySeries || lib.Series.Kind != string(MediaLibrarySeries)) {
				continue
			}
			byPath[key] = Video{Path: resolved, Name: f.Name, Size: info.Size(), ModifiedAt: info.ModTime(),
				Source: "local", CoverURL: localVideoThumbnailURL(resolved),
				LibraryID: lib.Series.ID, LibraryName: lib.Series.Name, LibraryKind: MediaLibraryKind(lib.Series.Kind)}
		}
	}
	warning := a.mergeQBVideos(ctx, byPath, query.Refresh)
	if err := ctx.Err(); err != nil {
		return VideoPage{}, err
	}
	search := strings.ToLower(strings.TrimSpace(query.Search))
	items := make([]Video, 0, len(byPath))
	for _, v := range byPath {
		if query.Source != "" && query.Source != "all" && v.Source != query.Source && !(query.Source == "qb" && v.QBHash != "") {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(strings.Join([]string{v.Name, v.Path, v.LibraryName, v.QBName, v.TorrentTitle, v.SiteID}, " ")), search) {
			continue
		}
		items = append(items, v)
	}
	sort.Slice(items, func(i, j int) bool {
		x, y := items[i], items[j]
		if strings.HasSuffix(query.Sort, "-desc") || query.Sort == "" {
			x, y = y, x
		}
		switch query.Sort {
		case "name-asc", "name-desc":
			if naturalLess(x.Name, y.Name) {
				return true
			}
			if naturalLess(y.Name, x.Name) {
				return false
			}
		case "size-asc", "size-desc":
			if x.Size != y.Size {
				return x.Size < y.Size
			}
		default:
			if !x.ModifiedAt.Equal(y.ModifiedAt) {
				return x.ModifiedAt.Before(y.ModifiedAt)
			}
		}
		return items[i].Path < items[j].Path
	})
	start := min(len(items), query.Offset)
	return VideoPage{Items: items[start:min(len(items), start+query.Limit)], Total: len(items), Offset: query.Offset, Limit: query.Limit, Warning: warning}, nil
}

// mergeQBVideos 按规范化后的实际文件路径关联。未完成文件不伪装成无任务视频。
func (a *App) mergeQBVideos(ctx context.Context, byPath map[string]Video, refresh bool) string {
	if a.effectiveQBConfig(ctx).URL == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	qb, err := a.qbClient(ctx)
	var tasks []qbittorrent.TorrentInfo
	if err == nil {
		tasks, err = qb.ListTorrents(ctx)
	}
	if err != nil {
		for key, v := range byPath {
			v.Source = "unknown"
			byPath[key] = v
		}
		return "无法连接 qB，当前显示媒体库视频，任务归属暂未核实。"
	}
	sites, err := a.store.VideoSitesByHash(ctx)
	warning := ""
	if err != nil {
		warning = "暂时无法核对站点信息，部分视频的来源未确认。"
	}
	valid := tasks[:0]
	for _, task := range tasks {
		if hash, err := normalizeQBTorrentHash(task.Hash); err == nil {
			task.Hash = hash
			valid = append(valid, task)
		}
	}
	sort.Slice(valid, func(i, j int) bool { return valid[i].Hash < valid[j].Hash })
	files := a.qbVideos.videoFiles(ctx, qb, valid, refresh)
	incomplete := map[string]bool{}
	var unknownRoots []string
	for _, task := range valid {
		entry, ok := files[task.Hash]
		if !ok {
			unknownRoots = append(unknownRoots, qbTorrentManagedRoot(task))
			warning = "部分 qB 文件清单不可用，请稍后刷新。"
			continue
		}
		site := sites[task.Hash]
		for _, file := range entry.videos {
			resolved, info, err := resolvePlaybackFile(task.SavePath, file.Name)
			if err != nil {
				continue
			}
			key := normalizedFilesystemPath(resolved)
			if file.Progress < 1 || file.Size <= 0 || info.Size() != file.Size || !fileReadable(resolved) {
				incomplete[key] = true
				continue
			}
			v := byPath[key]
			if v.QBHash != "" && (v.SiteID != "" || site.SiteID == "") {
				continue
			}
			v.Path, v.Name, v.Size, v.ModifiedAt = resolved, filepath.Base(resolved), info.Size(), info.ModTime()
			v.QBHash, v.QBName, v.QBFile = task.Hash, task.Name, file.Name
			v.Source, v.CoverURL = "qb_only", qbCoverURL(task.Hash, file.Index)
			v.ThumbnailURL = fmt.Sprintf("/api/playback/qb/%s/media/%d/thumbnail", task.Hash, file.Index)
			if sites == nil {
				v.Source = "unknown"
			} else if site.SiteID != "" {
				v.Source, v.SiteID, v.TorrentID, v.TorrentTitle = "site", site.SiteID, site.TorrentID, site.Title
				if site.HasCover {
					v.CoverURL = "/api/torrents/" + url.PathEscape(site.SiteID) + "/" + url.PathEscape(site.TorrentID) + "/cover"
				}
			}
			byPath[key] = v
		}
	}
	// 按最终归属计数，搜索和分页不能把多视频任务变成单视频任务。
	counts := make(map[string]int)
	for _, v := range byPath {
		if v.QBHash != "" {
			counts[v.QBHash]++
		}
	}
	for key, v := range byPath {
		if v.QBHash != "" {
			switch {
			case counts[v.QBHash] == 1:
				v.ThumbnailURL = ""
			case sites[v.QBHash].HasCover:
				v.CoverURL += "?image_only=true"
			case files[v.QBHash].hasPicture:
				v.CoverURL = "/api/qb/torrents/" + v.QBHash + "/cover?image_only=true"
			default:
				v.CoverURL, v.ThumbnailURL = v.ThumbnailURL, ""
			}
			byPath[key] = v
			continue
		}
		if incomplete[key] {
			delete(byPath, key)
			continue
		}
		if filesystemPathManagedByRoots(key, unknownRoots) {
			v.Source = "unknown"
			byPath[key] = v
		}
	}
	return warning
}
