package core

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"nexusbridge/internal/storage"
)

// TestFileFavorites 验证顺序、路径去重、Unicode 别名和整批校验失败后的持久化结果。
func TestFileFavorites(t *testing.T) {
	app, _ := recoveryTestApp(t, "")
	ctx := t.Context()
	initial, err := app.ListFileFavorites(ctx)
	if err != nil || initial.Items == nil || len(initial.Items) != 0 {
		t.Fatalf("初始收藏异常：%+v %v", initial, err)
	}
	root := t.TempDir()
	first := filepath.Join(root, "Z")
	duplicate := first
	if runtime.GOOS == "windows" {
		duplicate = strings.ToLower(first)
	}
	name := strings.Repeat("影", 80)
	want := []FileFavorite{{Path: first, Name: name}, {Path: filepath.Join(root, "A")}}
	items := []FileFavorite{{Path: " " + first + string(filepath.Separator) + "." + string(filepath.Separator) + " ", Name: " " + name + " "}, want[1], {Path: duplicate, Name: "重复"}}
	saved, err := app.SaveFileFavorites(ctx, SaveFileFavoritesRequest{Items: items})
	if err != nil || !slices.Equal(saved.Items, want) {
		t.Fatalf("收藏顺序或别名异常：%+v %v", saved, err)
	}
	many := make([]FileFavorite, 51)
	for i := range many {
		many[i].Path = filepath.Join(root, fmt.Sprint(i))
	}
	for _, bad := range [][]FileFavorite{nil, {{Path: " "}}, {{Path: "relative"}}, {{Path: first + "\x00"}}, {{Path: first, Name: name + "字"}}, many} {
		if _, err := app.SaveFileFavorites(ctx, SaveFileFavoritesRequest{Items: bad}); !errors.Is(err, ErrInvalidFileFavorites) {
			t.Fatalf("未拒绝无效收藏：%+v %v", bad, err)
		}
	}
	var stored FileFavoritesResult
	if ok, err := app.store.LoadSetting(ctx, storage.FileFavoritesSettingKey, &stored); err != nil || !ok || !slices.Equal(stored.Items, want) {
		t.Fatalf("校验失败覆盖了持久化收藏：%+v %v", stored, err)
	}
	if _, err := app.SaveFileFavorites(ctx, SaveFileFavoritesRequest{Items: many[:50]}); err != nil {
		t.Fatal(err)
	}
	current, err := app.ListFileFavorites(ctx)
	if err != nil || !slices.Equal(current.Items, many[:50]) {
		t.Fatalf("50 条边界读写失败：%+v %v", current, err)
	}
}
