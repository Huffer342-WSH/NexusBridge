package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nexusbridge/internal/qbittorrent"
)

func writeBrowseFile(t *testing.T, root, name string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func expireBrowseSnapshot(app *App) {
	app.qbFiles.mu.Lock()
	defer app.qbFiles.mu.Unlock()
	old := *app.qbFiles.snapshot
	old.syncedAt = time.Now().Add(-16 * time.Second)
	app.qbFiles.snapshot = &old
}

// TestQBFileIndexIncremental 验证任务指纹、独立内容有效期、写操作失效和目录去重。
func TestQBFileIndexIncremental(t *testing.T) {
	root := t.TempDir()
	writeBrowseFile(t, root, "group/a")
	writeBrowseFile(t, root, "group/b")
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	var lists, first, second, completed atomic.Int32
	var moved, removed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/torrents/info":
			lists.Add(1)
			tasks := []qbittorrent.TorrentInfo{{Hash: strings.ToUpper(a), SavePath: root, Completed: int64(completed.Load())}}
			if !removed.Load() {
				tasks = append(tasks, qbittorrent.TorrentInfo{Hash: b, SavePath: root, State: fmt.Sprint(completed.Load())})
			}
			_ = json.NewEncoder(w).Encode(tasks)
		case "/api/v2/torrents/files":
			switch strings.ToLower(r.URL.Query().Get("hash")) {
			case a:
				first.Add(1)
				if moved.Load() {
					fmt.Fprint(w, `[{"name":"group/b"}]`)
				} else {
					fmt.Fprint(w, `[{"name":"group/a"},{"name":"group/b"}]`)
				}
			case b:
				second.Add(1)
				fmt.Fprint(w, `[{"name":"group/a"}]`)
			default:
				t.Error("读取了未知任务")
			}
		case "/api/v2/torrents/setAutoManagement":
		case "/api/v2/torrents/setLocation":
			moved.Store(true)
		case "/api/v2/torrents/delete":
			removed.Store(true)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	app, _ := recoveryTestApp(t, srv.URL)
	group := filepath.Join(root, "group")
	browse := func(path string, force bool) []FileEntry {
		t.Helper()
		res, err := app.BrowseFiles(t.Context(), FileBrowseRequest{Path: path, RefreshQB: force})
		if err != nil || !res.QBConnected || res.QBSyncedAt == nil || res.QBSyncing {
			t.Fatalf("同步浏览异常：%+v %v", res, err)
		}
		return res.Entries
	}
	entries := browse(root, false)
	if len(entries) != 1 || len(entries[0].QBTasks) != 2 || entries[0].QBTasks[0].Hash != a {
		t.Fatalf("目录应聚合两项任务且去重：%+v", entries)
	}
	entries[0].QBTasks[0].Hash = "changed"
	entries = browse(group, false)
	if len(entries[0].QBTasks) != 2 || entries[0].QBTasks[0].Hash != a || len(entries[1].QBTasks) != 1 || lists.Load() != 1 {
		t.Fatalf("热快照被修改或重复请求：%+v", entries)
	}
	completed.Store(1)
	expireBrowseSnapshot(app)
	entries = browse(group, false)
	if lists.Load() != 2 || first.Load() != 2 || second.Load() != 1 || entries[0].QBTasks[1].State != "1" {
		t.Fatalf("只应重读指纹变化的清单：%d/%d %+v", first.Load(), second.Load(), entries)
	}
	app.qbFiles.mu.Lock()
	item := app.qbFiles.cache[b]
	item.cachedAt = time.Now().Add(-6 * time.Minute)
	app.qbFiles.cache[b] = item
	app.qbFiles.mu.Unlock()
	expireBrowseSnapshot(app)
	browse(group, false)
	if first.Load() != 2 || second.Load() != 2 {
		t.Fatal("文件清单超过 5 分钟未独立更新")
	}
	if err := app.ManageQBTorrent(t.Context(), a, QBManagementRequest{Location: &root}); err != nil {
		t.Fatal(err)
	}
	entries = browse(group, false)
	if len(entries[0].QBTasks) != 1 || entries[0].QBTasks[0].Hash != b || first.Load() != 3 || second.Load() != 2 {
		t.Fatalf("管理操作未精确失效：%+v", entries)
	}
	// 在热快照之后从外部改回共享路径，删除必须绕过缓存，实时读出冲突。
	moved.Store(false)
	if err := app.DeleteQBTorrent(t.Context(), b, true); !errors.Is(err, ErrQBDeleteFilesBlocked) || !strings.Contains(err.Error(), "另一 qB 任务") || removed.Load() {
		t.Fatalf("共享文件被热快照误判为独占：%v", err)
	}
	moved.Store(true)
	if first.Load() != 4 || second.Load() != 3 {
		t.Fatal("删除保护未实时读取两个任务的文件清单")
	}
	if err := app.DeleteQBTorrent(t.Context(), b, false); err != nil {
		t.Fatal(err)
	}
	if entries = browse(group, false); len(entries[0].QBTasks) != 0 || first.Load() != 4 {
		t.Fatalf("已删除任务残留：%+v", entries)
	}
	browse(group, true)
	if first.Load() != 5 {
		t.Fatal("强制同步未重新读取文件清单")
	}
	if _, err := app.SaveQBittorrentConfig(t.Context(), app.GetQBittorrentConfig(t.Context())); err != nil {
		t.Fatal(err)
	}
	browse(group, false)
	if first.Load() != 6 {
		t.Fatal("配置切换后复用了原实例清单")
	}
}

// TestBrowseFilesAsync 用阻塞的回环请求验证冷启动、过期、显式刷新和等待者取消。
func TestBrowseFilesAsync(t *testing.T) {
	root := t.TempDir()
	writeBrowseFile(t, root, "clip")
	var lists, reads atomic.Int32
	started, release := make(chan int32, 5), make(chan struct{}, 5)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/info") {
			n := lists.Add(1)
			started <- n
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			_ = json.NewEncoder(w).Encode([]qbittorrent.TorrentInfo{{Hash: "a", SavePath: root, State: fmt.Sprint(n)}})
			return
		}
		reads.Add(1)
		fmt.Fprint(w, `[{"name":"clip"}]`)
	}))
	t.Cleanup(srv.Close)
	app, _ := recoveryTestApp(t, srv.URL)
	no := false
	result, err := app.BrowseFiles(t.Context(), FileBrowseRequest{Path: root, IncludeQB: &no, RefreshQB: true})
	if err != nil || len(result.Entries) != 1 || result.QBSyncing || result.QBSyncedAt != nil || lists.Load() != 0 {
		t.Fatalf("应跳过 qB：%+v %v", result, err)
	}
	if _, err := app.BrowseFiles(t.Context(), FileBrowseRequest{Path: root, QBMode: "other"}); err == nil {
		t.Fatal("应拒绝非法模式")
	}
	roots, err := app.BrowseFiles(t.Context(), FileBrowseRequest{IncludeQB: &no})
	raw, _ := json.Marshal(roots)
	if err != nil || len(roots.Entries) == 0 || strings.Contains(string(raw), "modified_at") {
		t.Fatalf("根目录时间异常：%s %v", raw, err)
	}
	for round := int32(1); round <= 3; round++ {
		if round == 2 {
			expireBrowseSnapshot(app)
		}
		req := FileBrowseRequest{Path: root, QBMode: "cached", RefreshQB: round == 3}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		result, err = app.BrowseFiles(ctx, req)
		cancel()
		if err != nil || !result.QBSyncing || len(result.Entries) != 1 {
			t.Fatalf("未立即返回磁盘条目：%+v %v", result, err)
		}
		if round == 1 {
			if result.QBSyncedAt != nil || len(result.Entries[0].QBTasks) != 0 {
				t.Fatal("冷启动不应伪造归属")
			}
		} else if result.QBSyncedAt == nil || len(result.Entries[0].QBTasks) != 1 || result.Entries[0].QBTasks[0].State != fmt.Sprint(round-1) {
			t.Fatalf("未保留旧归属：%+v", result)
		}
		select {
		case n := <-started:
			if n != round {
				t.Fatalf("重复刷新：%d", n)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("未启动后台刷新")
		}
		var group sync.WaitGroup
		for range 12 {
			group.Go(func() {
				res, err := app.BrowseFiles(t.Context(), req)
				if err != nil || !res.QBSyncing {
					t.Errorf("并发请求未共享刷新：%+v %v", res, err)
				}
			})
		}
		group.Wait()
		if _, err = app.BrowseFiles(ctx, FileBrowseRequest{Path: root, QBMode: "sync"}); !errors.Is(err, context.Canceled) {
			t.Fatalf("取消等待异常：%v", err)
		}
		release <- struct{}{}
		result, err = app.BrowseFiles(t.Context(), FileBrowseRequest{Path: root, QBMode: "sync"})
		if err != nil || result.QBSyncing || !result.QBConnected || len(result.Entries[0].QBTasks) != 1 || result.Entries[0].QBTasks[0].State != fmt.Sprint(round) || lists.Load() != round || reads.Load() != []int32{0, 1, 1, 2}[round] {
			t.Fatalf("刷新结果错误：%+v %v，任务/文件读取 %d/%d", result, err, lists.Load(), reads.Load())
		}
		hot, err := app.BrowseFiles(t.Context(), FileBrowseRequest{Path: root, QBMode: "cached"})
		if err != nil || hot.QBSyncing || !hot.QBConnected || !hot.QBSyncedAt.Equal(*result.QBSyncedAt) {
			t.Fatalf("热快照未命中：%+v %v", hot, err)
		}
	}
}

// TestQBFileIndexWriteDuringBuild 确保写入不会被在途的旧文件清单覆盖。
func TestQBFileIndexWriteDuringBuild(t *testing.T) {
	root := t.TempDir()
	writeBrowseFile(t, root, "before")
	writeBrowseFile(t, root, "after")
	started, release := make(chan struct{}), make(chan struct{})
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/info") {
			_ = json.NewEncoder(w).Encode([]qbittorrent.TorrentInfo{{Hash: "a", SavePath: root}})
			return
		}
		if reads.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			fmt.Fprint(w, `[{"name":"before"}]`)
		} else {
			fmt.Fprint(w, `[{"name":"after"}]`)
		}
	}))
	t.Cleanup(srv.Close)
	app, _ := recoveryTestApp(t, srv.URL)
	if _, err := app.BrowseFiles(t.Context(), FileBrowseRequest{Path: root, QBMode: "cached"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("文件读取未启动")
	}
	app.invalidateQBPoll("A")
	close(release)
	res, err := app.BrowseFiles(t.Context(), FileBrowseRequest{Path: root})
	if err != nil || reads.Load() != 2 || len(res.Entries[0].QBTasks) != 1 || len(res.Entries[1].QBTasks) != 0 {
		t.Fatalf("发布了写操作前的快照：%+v %v", res, err)
	}
}

// TestQBFileIndexBoundedWorkers 验证冷启动能并发读取，同时限制在途请求和重复哈希。
func TestQBFileIndexBoundedWorkers(t *testing.T) {
	root := t.TempDir()
	writeBrowseFile(t, root, "clip")
	tasks := make([]qbittorrent.TorrentInfo, 24)
	for i := range tasks {
		tasks[i] = qbittorrent.TorrentInfo{Hash: fmt.Sprintf("%040x", i), SavePath: root}
	}
	tasks = append(tasks, tasks[0])
	started := make(chan struct{}, len(tasks))
	release := make(chan struct{})
	var active, reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/info") {
			_ = json.NewEncoder(w).Encode(tasks)
			return
		}
		if n := active.Add(1); n > 8 {
			t.Errorf("并发清单读取超出上限：%d", n)
		}
		defer active.Add(-1)
		reads.Add(1)
		started <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, `[{"name":"clip"}]`)
	}))
	t.Cleanup(srv.Close)
	app, _ := recoveryTestApp(t, srv.URL)
	if _, err := app.BrowseFiles(t.Context(), FileBrowseRequest{Path: root, QBMode: "cached"}); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("冷启动并发读取不足")
		}
	}
	close(release)
	result, err := app.BrowseFiles(t.Context(), FileBrowseRequest{Path: root})
	if err != nil || reads.Load() != 24 || len(result.Entries[0].QBTasks) != 24 {
		t.Fatalf("哈希去重或聚合错误：读取 %d 次，%+v %v", reads.Load(), result, err)
	}
}

// TestQBFileIndexEmptyList 验证未就绪的空清单会阻止扫描，下一轮能立即重试。
func TestQBFileIndexEmptyList(t *testing.T) {
	root := t.TempDir()
	writeBrowseFile(t, root, "clip")
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/info") {
			_ = json.NewEncoder(w).Encode([]qbittorrent.TorrentInfo{{Hash: "abc", SavePath: root}})
		} else if reads.Add(1) <= 2 {
			fmt.Fprint(w, "[]")
		} else {
			fmt.Fprint(w, `[{"name":"clip"}]`)
		}
	}))
	t.Cleanup(srv.Close)
	app, _ := recoveryTestApp(t, srv.URL)
	browse, err := app.BrowseFiles(t.Context(), FileBrowseRequest{Path: root})
	if err != nil || browse.QBConnected || !strings.Contains(browse.QBError, "清单为空") {
		t.Fatalf("空清单未报告归属缺失：%+v %v", browse, err)
	}
	req := RecoveryScanRequest{Path: root}
	if _, err := app.ScanRecoveryCandidates(t.Context(), req); err == nil || !strings.Contains(err.Error(), "清单为空") {
		t.Fatalf("空清单时仍可扫描：%v", err)
	}
	scan, err := app.ScanRecoveryCandidates(t.Context(), req)
	if err != nil || len(scan.Items) != 0 || reads.Load() != 3 {
		t.Fatalf("未恢复真实归属：%+v %v", scan, err)
	}
}

// TestQBFileIndexContinuousInvalidation 每次读清单期间均产生新写入，等待者应能逐轮返回。
func TestQBFileIndexContinuousInvalidation(t *testing.T) {
	root := t.TempDir()
	writeBrowseFile(t, root, "after")
	writeBrowseFile(t, root, "before")
	var app *App
	var reads atomic.Int32
	var settled atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/info") {
			_ = json.NewEncoder(w).Encode([]qbittorrent.TorrentInfo{{Hash: "abc", SavePath: root}})
			return
		}
		reads.Add(1)
		if !settled.Load() {
			app.invalidateQBFileIndex("abc")
			fmt.Fprint(w, `[{"name":"before"}]`)
		} else {
			fmt.Fprint(w, `[{"name":"after"}]`)
		}
	}))
	t.Cleanup(srv.Close)
	app, _ = recoveryTestApp(t, srv.URL)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	defer settled.Store(true)
	for round := int32(1); round <= 5; round++ {
		settled.Store(round == 5)
		result, err := app.BrowseFiles(ctx, FileBrowseRequest{Path: root, QBMode: "sync"})
		owned := 1
		if settled.Load() {
			owned = 0
		}
		if err != nil || !result.QBConnected || reads.Load() != round || len(result.Entries) != 2 ||
			len(result.Entries[owned].QBTasks) != 1 || len(result.Entries[1-owned].QBTasks) != 0 {
			t.Fatalf("第 %d 轮未及时发布或遗失失效：%+v %v", round, result, err)
		}
	}
}

// TestQBFileIndexSwitchDuringBuild 验证旧实例迟到的清单不会发布给同步等待者或污染新缓存。
func TestQBFileIndexSwitchDuringBuild(t *testing.T) {
	root := t.TempDir()
	writeBrowseFile(t, root, "new")
	writeBrowseFile(t, root, "old")
	started, release := make(chan struct{}), make(chan struct{})
	server := func(name string) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/info") {
				_ = json.NewEncoder(w).Encode([]qbittorrent.TorrentInfo{{Hash: "abc", SavePath: root}})
				return
			}
			if name == "old" {
				close(started)
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
			}
			fmt.Fprintf(w, `[{"name":%q}]`, name)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	old, next := server("old"), server("new")
	app, _ := recoveryTestApp(t, old.URL)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := app.BrowseFiles(ctx, FileBrowseRequest{Path: root, QBMode: "cached"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cfg := app.GetQBittorrentConfig(ctx)
	cfg.URL = next.URL
	if _, err := app.SaveQBittorrentConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	close(release)
	for _, mode := range []string{"sync", "cached"} {
		result, err := app.BrowseFiles(ctx, FileBrowseRequest{Path: root, QBMode: mode})
		if err != nil || !result.QBConnected || result.QBSyncing || len(result.Entries) != 2 || len(result.Entries[0].QBTasks) != 1 || len(result.Entries[1].QBTasks) != 0 {
			t.Fatalf("新实例读取到旧归属：%+v %v", result, err)
		}
	}
}
