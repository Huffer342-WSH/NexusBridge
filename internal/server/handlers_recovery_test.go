package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nexusbridge/internal/config"
	"nexusbridge/internal/core"
)

// TestFileManagerHTTP 通过完整路由验证收藏替换、重启持久化、错误响应和浏览请求兼容性。
func TestFileManagerHTTP(t *testing.T) {
	cfg := config.Default()
	cfg.SitesDir = t.TempDir()
	cfg.Storage.Path = filepath.Join(t.TempDir(), "files.db")
	cfg.QBittorrent = config.QBittorrentConfig{}
	newApp := func() *core.App {
		app, err := core.NewApp(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		return app
	}
	app := newApp()
	handler := New(cfg, app, "").Handler()
	call := func(method, path, body string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != status {
			t.Fatalf("%s %s 返回 %d：%s", method, path, w.Code, w.Body)
		}
		return strings.TrimSpace(w.Body.String())
	}
	const favorites = "/api/files/favorites"
	const browse = "/api/files/browse"
	if body := call(http.MethodGet, favorites, "", 200); body != `{"items":[]}` {
		t.Fatalf("初始响应：%s", body)
	}
	root := t.TempDir()
	payload, _ := json.Marshal(core.SaveFileFavoritesRequest{Items: []core.FileFavorite{{Path: root, Name: "影视"}, {Path: root}}})
	saved := call(http.MethodPut, favorites, string(payload), 200)
	var got core.FileFavoritesResult
	if err := json.Unmarshal([]byte(saved), &got); err != nil || len(got.Items) != 1 || got.Items[0].Path != root || got.Items[0].Name != "影视" {
		t.Fatalf("收藏响应异常：%s %v", saved, err)
	}
	for _, bad := range []string{"{", "{}", `{"items":null}`, `{"items":[{"path":"relative"}]}`} {
		call(http.MethodPut, favorites, bad, 400)
	}
	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
	app = newApp()
	defer app.Close()
	handler = New(cfg, app, "").Handler()
	if loaded := call(http.MethodGet, favorites, "", 200); loaded != saved {
		t.Fatalf("重启后收藏变化：%s", loaded)
	}
	if cleared := call(http.MethodPut, favorites, `{"items":[]}`, 200); cleared != `{"items":[]}` || call(http.MethodGet, favorites, "", 200) != cleared {
		t.Fatal("清空收藏失败")
	}
	call(http.MethodPost, browse, `{"qb_mode":"invalid"}`, 400)
	body := call(http.MethodPost, browse, `{"include_qb":false,"qb_mode":"cached","refresh_qb":true}`, 200)
	if strings.Contains(body, "qb_error") || strings.Contains(body, "qb_syncing") || strings.Contains(body, "modified_at") || !strings.Contains(body, `"is_root":true`) {
		t.Fatalf("纯磁盘根目录响应异常：%s", body)
	}
	pathOnly, _ := json.Marshal(map[string]string{"path": root})
	body = call(http.MethodPost, browse, string(pathOnly), 200)
	if !strings.Contains(body, "qb_error") || !strings.Contains(body, `"entries":[]`) {
		t.Fatalf("旧版请求应默认同步并返回 qB 诊断：%s", body)
	}
}

// TestRecoveryScanErrorPreview 验证预览查询失败时 HTTP 响应仍包含合法的预览对象。
func TestRecoveryScanErrorPreview(t *testing.T) {
	qb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("[]"))
	}))
	defer qb.Close()
	cfg := config.Default()
	cfg.SitesDir = t.TempDir()
	cfg.Storage.Path = filepath.Join(t.TempDir(), "scan.db")
	cfg.QBittorrent = config.QBittorrentConfig{URL: qb.URL, AuthMode: "api_key", APIKey: "fixture"}
	app, err := core.NewApp(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	root := t.TempDir()
	file := filepath.Join(root, "clip")
	if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(core.RecoveryScanRequest{Path: root, SearchMode: "site", SiteIDs: []string{"unknown"}})
	w := httptest.NewRecorder()
	New(cfg, app, "").Handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/qb/recovery/scan", strings.NewReader(string(body))))
	var result core.RecoveryScanResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 200 || len(result.Items) != 1 {
		t.Fatalf("扫描失败：%s %v", w.Body, err)
	}
	item := result.Items[0]
	p := item.Preview
	if item.Status != "error" || item.Reason == "" || p.Path != file || p.Source != "none" || p.SearchMode != "site" || p.Matches == nil || len(p.Matches) != 0 {
		t.Fatalf("错误条目违反预览契约：%s", w.Body)
	}
}
