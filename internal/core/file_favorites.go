package core

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"nexusbridge/internal/storage"
)

// ErrInvalidFileFavorites 表示请求中的目录收藏不符合约束。
var ErrInvalidFileFavorites = errors.New("invalid file favorites")

// FileFavorite 表示本机绝对目录路径及可选别名。
type FileFavorite struct {
	Path string `json:"path"`
	Name string `json:"name,omitempty"`
}

// FileFavoritesResult 按用户指定的顺序返回收藏。
type FileFavoritesResult struct {
	Items []FileFavorite `json:"items"`
}

// SaveFileFavoritesRequest 全量替换目录收藏，空数组表示清空。
type SaveFileFavoritesRequest struct {
	Items []FileFavorite `json:"items"`
}

// ListFileFavorites 返回当前实例共享的目录收藏。
func (a *App) ListFileFavorites(ctx context.Context) (FileFavoritesResult, error) {
	result := FileFavoritesResult{Items: []FileFavorite{}}
	_, err := a.store.LoadSetting(ctx, storage.FileFavoritesSettingKey, &result)
	return result, err
}

// SaveFileFavorites 先校验整份列表，再按规范路径保留首次出现的条目。允许暂时离线的目录。
func (a *App) SaveFileFavorites(ctx context.Context, req SaveFileFavoritesRequest) (FileFavoritesResult, error) {
	if req.Items == nil || len(req.Items) > 50 {
		return FileFavoritesResult{}, fmt.Errorf("%w: items must be an array of at most 50 entries", ErrInvalidFileFavorites)
	}
	result := FileFavoritesResult{Items: make([]FileFavorite, 0, len(req.Items))}
	seen := make(map[string]bool, len(req.Items))
	for i, item := range req.Items {
		item.Path = strings.TrimSpace(item.Path)
		item.Name = strings.TrimSpace(item.Name)
		if !filepath.IsAbs(item.Path) || strings.ContainsRune(item.Path, '\x00') {
			return FileFavoritesResult{}, fmt.Errorf("%w: items[%d].path must be absolute", ErrInvalidFileFavorites, i)
		}
		if utf8.RuneCountInString(item.Name) > 80 {
			return FileFavoritesResult{}, fmt.Errorf("%w: items[%d].name exceeds 80 characters", ErrInvalidFileFavorites, i)
		}
		item.Path = filepath.Clean(item.Path)
		key := normalizedFilesystemPath(item.Path)
		if !seen[key] {
			seen[key] = true
			result.Items = append(result.Items, item)
		}
	}
	if err := a.store.SaveSetting(ctx, storage.FileFavoritesSettingKey, result); err != nil {
		return FileFavoritesResult{}, err
	}
	return result, nil
}
