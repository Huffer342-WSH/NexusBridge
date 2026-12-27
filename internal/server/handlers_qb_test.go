package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"nexusbridge/internal/config"
	"nexusbridge/internal/core"
	"nexusbridge/internal/qbittorrent"
)

// TestDeleteQBTorrentOwnership 通过真实路由核实清单读取失败、路径别名以及保留文件的降级操作。
func TestDeleteQBTorrentOwnership(t *testing.T) {
	root := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if runtime.GOOS == "windows" {
		// Windows 普通用户无需符号链接权限即可创建目录联接。
		cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
			"New-Item -ItemType Junction -Path $env:TEST_LINK -Target $env:TEST_ROOT -ErrorAction Stop")
		cmd.Env = append(os.Environ(), "TEST_LINK="+alias, "TEST_ROOT="+root)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("创建目录联接：%v %s", err, out)
		}
	} else if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	hash, other := strings.Repeat("a", 40), strings.Repeat("b", 40)
	tasks := []qbittorrent.TorrentInfo{{Hash: hash, SavePath: alias}, {Hash: other, SavePath: root}}
	var mode atomic.Value
	var deleted, reads atomic.Int32
	qb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/torrents/info":
			if mode.Load() == "nested-link" {
				_ = json.NewEncoder(w).Encode([]qbittorrent.TorrentInfo{
					{Hash: hash, SavePath: root}, {Hash: other, SavePath: filepath.Dir(alias)},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(tasks)
		case "/api/v2/torrents/files":
			reads.Add(1)
			target := r.URL.Query().Get("hash") == hash
			current := mode.Load().(string)
			if current == "target-error" && target || current == "other-error" && !target {
				http.Error(w, "unavailable", 500)
			} else if current == "target-empty" && target || current == "other-empty" && !target {
				fmt.Fprint(w, "[]")
			} else if current == "unsafe" && target {
				fmt.Fprint(w, `[{"name":"../escape"}]`)
			} else if target {
				fmt.Fprint(w, `[{"name":"unique"},{"name":"nested/shared","index":1,"priority":0}]`)
			} else if current == "nested-link" {
				fmt.Fprint(w, `[{"name":"alias/nested/shared"}]`)
			} else {
				fmt.Fprint(w, `[{"name":"nested/shared"}]`)
			}
		case "/api/v2/torrents/delete":
			deleted.Add(1)
			if r.FormValue("deleteFiles") != "false" || r.FormValue("hashes") != hash {
				t.Error("向 qB 提交了不安全的删除")
			}
		default:
			t.Errorf("意外请求 %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer qb.Close()
	cfg := config.Default()
	cfg.SitesDir = t.TempDir()
	cfg.Storage.Path = filepath.Join(t.TempDir(), "test.db")
	cfg.QBittorrent = config.QBittorrentConfig{URL: qb.URL, AuthMode: "api_key", APIKey: "fixture"}
	app, err := core.NewApp(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	h := New(cfg, app, "").Handler()
	for _, body := range []string{"{}", `{"delete_files":null}`} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("DELETE", "/api/qb/torrents/"+hash, strings.NewReader(body)))
		if w.Code != http.StatusBadRequest || deleted.Load() != 0 {
			t.Fatalf("未明确选择是否删文件时应拒绝删除，HTTP %d", w.Code)
		}
	}
	remove := func(files bool) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("DELETE", "/api/qb/torrents/"+hash, strings.NewReader(fmt.Sprintf(`{"delete_files":%t}`, files))))
		return w.Code
	}
	for _, scenario := range []string{"target-error", "target-empty", "unsafe", "other-error", "other-empty", "shared", "nested-link"} {
		mode.Store(scenario)
		reads.Store(0)
		wantReads := int32(1)
		if strings.HasPrefix(scenario, "other") || scenario == "shared" || scenario == "nested-link" {
			wantReads = 2
		}
		if code := remove(true); code != 409 || deleted.Load() != 0 || reads.Load() < wantReads {
			t.Fatalf("%s 未实时拦截删除，HTTP %d，读取 %d，删除 %d", scenario, code, reads.Load(), deleted.Load())
		}
	}
	reads.Store(0)
	if code := remove(false); code != 200 || deleted.Load() != 1 || reads.Load() != 0 {
		t.Fatalf("仅移除任务失败，HTTP %d，读取 %d，删除 %d", code, reads.Load(), deleted.Load())
	}
}
