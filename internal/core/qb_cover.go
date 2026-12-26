package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"io"
	"os"
	"path"
	"sort"
	"strings"

	_ "golang.org/x/image/bmp"

	"nexusbridge/internal/qbittorrent"
)

// qbCoverURL 固定任务身份和视频索引，图片始终优先于视频截图。
func qbCoverURL(hash string, index int) string {
	return fmt.Sprintf("/api/qb/torrents/%s/cover?file_index=%d", hash, index)
}

// FetchQBCover 只选用同一任务中已经下载完整且实际可读的文件。
func (a *App) FetchQBCover(ctx context.Context, hash string, fileIndex *int, imageOnly bool) (CoverImage, error) {
	hash, err := normalizeQBTorrentHash(hash)
	if err != nil {
		return CoverImage{}, err
	}
	task, files, err := a.playbackQBContents(ctx, hash)
	if err != nil {
		return CoverImage{}, err
	}
	var pictures, videos []qbittorrent.TorrentContent
	for _, f := range files {
		if f.Progress < 1 || f.Size <= 0 {
			continue
		}
		kind, _, _ := playbackMediaType(f.Name)
		switch kind {
		case PlaybackMediaImage:
			if f.Size <= maxCoverSourceBytes {
				pictures = append(pictures, f)
			}
		case PlaybackMediaVideo:
			if fileIndex == nil || *fileIndex == f.Index {
				videos = append(videos, f)
			}
		}
	}
	if fileIndex != nil && len(videos) == 0 {
		return CoverImage{}, ErrPlaybackNotFound
	}

	sort.SliceStable(pictures, func(i, j int) bool {
		left, right := coverNameRank(pictures[i].Name), coverNameRank(pictures[j].Name)
		if left != right {
			return left < right
		}
		return naturalLess(pictures[i].Name, pictures[j].Name)
	})
	for _, f := range pictures {
		if err := ctx.Err(); err != nil {
			return CoverImage{}, err
		}
		if cover, ok := a.readQBCoverImage(ctx, task.SavePath, f); ok {
			return cover, nil
		}
	}

	// 组合预览的截图由文件缩略图接口提供，避免把同一帧再当成封面。
	if imageOnly {
		return CoverImage{}, ErrPlaybackNotFound
	}
	sort.SliceStable(videos, func(i, j int) bool { return videos[i].Size > videos[j].Size })
	for _, f := range videos {
		if err := ctx.Err(); err != nil {
			return CoverImage{}, err
		}
		resolved, info, err := resolvePlaybackFile(task.SavePath, f.Name)
		if err != nil || info.Size() != f.Size {
			continue
		}
		thumb, err := a.videoThumbnail.Get(ctx, resolved)
		if err == nil {
			return CoverImage{Local: true, Path: thumb.Path, ContentType: "image/jpeg", SHA256: thumb.ETag, ModTime: thumb.ModTime}, nil
		}
	}
	return CoverImage{}, ErrPlaybackNotFound
}

// coverNameRank 优先选择明确标为封面的图片，其余按自然文件名排序。
func coverNameRank(name string) int {
	base := strings.ToLower(path.Base(strings.ReplaceAll(name, "\\", "/")))
	base = strings.TrimSuffix(base, path.Ext(base))
	switch base {
	case "cover", "poster", "folder", "front", "封面", "海报":
		return 0
	}
	if strings.Contains(base, "cover") || strings.Contains(base, "poster") || strings.Contains(base, "封面") {
		return 1
	}
	return 2
}

// readQBCoverImage 核对实际大小及图片内容，损坏、越界或不可读时继续下一个候选。
func (a *App) readQBCoverImage(ctx context.Context, root string, candidate qbittorrent.TorrentContent) (CoverImage, bool) {
	select {
	case a.coverDecodeSlots <- struct{}{}:
		defer func() { <-a.coverDecodeSlots }()
	case <-ctx.Done():
		return CoverImage{}, false
	}
	resolved, info, err := resolvePlaybackFile(root, candidate.Name)
	if err != nil || info.Size() != candidate.Size {
		return CoverImage{}, false
	}
	file, err := os.Open(resolved)
	if err != nil {
		return CoverImage{}, false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, candidate.Size+1))
	if err != nil || int64(len(data)) != candidate.Size {
		return CoverImage{}, false
	}
	if len(data) >= 12 && (string(data[4:12]) == "ftypavif" || string(data[4:12]) == "ftypavis") {
		thumb, err := a.videoThumbnail.GetStill(ctx, resolved)
		if err != nil {
			return CoverImage{}, false
		}
		return CoverImage{Local: true, Path: thumb.Path, ContentType: "image/jpeg", SHA256: thumb.ETag, ModTime: thumb.ModTime}, true
	}
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width) > maxCoverDecodedPixels/int64(cfg.Height) {
		return CoverImage{}, false
	}
	if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return CoverImage{}, false
	}
	return CoverImage{
		Local: true, Data: data, ContentType: "image/" + kind, FileSize: info.Size(),
		SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), ModTime: info.ModTime(),
	}, true
}
