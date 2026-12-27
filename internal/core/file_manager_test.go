package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nexusbridge/internal/qbittorrent"
	"nexusbridge/internal/storage"
)

func makeBrowseLink(t *testing.T, target, alias string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "New-Item -ItemType Junction -Path $env:TEST_LINK -Target $env:TEST_ROOT -ErrorAction Stop")
		cmd.Env = append(os.Environ(), "TEST_LINK="+alias, "TEST_ROOT="+target)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("创建目录联接失败：%v %s", err, out)
		}
	} else if err := os.Symlink(target, alias); err != nil {
		t.Fatal(err)
	}
}

// TestRecoveryScanOwnership 使用真实目录别名和大小签名验证混合目录及其未归属子项。
func TestRecoveryScanOwnership(t *testing.T) {
	root := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	makeBrowseLink(t, root, alias)
	writeBrowseFile(t, root, "mixed/owned")
	writeBrowseFile(t, root, "mixed/free")
	writeBrowseFile(t, root, "mixed/sub/clip")
	writeBrowseFile(t, root, "broken/clip")
	makeBrowseLink(t, t.TempDir(), filepath.Join(root, "broken", "link"))
	var reads, lists atomic.Int32
	var down atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/torrents/info":
			lists.Add(1)
			_ = json.NewEncoder(w).Encode([]qbittorrent.TorrentInfo{{Hash: "abc", SavePath: alias, ContentPath: filepath.Join(alias, "mixed")}})
		case "/api/v2/torrents/files":
			reads.Add(1)
			if down.Load() {
				http.Error(w, "unavailable", 500)
				return
			}
			fmt.Fprint(w, `[{"name":"mixed/owned"}]`)
		case "/api/v2/torrents/categories":
			fmt.Fprint(w, "{}")
		case "/api/v2/app/defaultSavePath":
			fmt.Fprint(w, root)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	app, _ := recoveryTestApp(t, srv.URL)
	ctx := t.Context()
	if _, err := app.store.UpsertTorrents(ctx, []storage.TorrentRecord{{SiteID: "fixture", TorrentID: "1", Title: "clip"}}); err != nil {
		t.Fatal(err)
	}
	if err := app.store.SaveTorrentFile(ctx, storage.TorrentFileRecord{SiteID: "fixture", TorrentID: "1", Data: []byte("d4:infod6:lengthi4e4:name4:clip12:piece lengthi16384e6:pieces20:01234567890123456789ee"), SizeCounts: map[int64]int{4: 1}}); err != nil {
		t.Fatal(err)
	}
	for _, base := range []string{root, alias} {
		browse, err := app.BrowseFiles(ctx, FileBrowseRequest{Path: filepath.Join(base, "mixed")})
		if err != nil || !browse.QBConnected || len(browse.Entries) != 3 || browse.Entries[2].Name != "owned" || len(browse.Entries[2].QBTasks) != 1 || len(browse.Entries[1].QBTasks) != 0 {
			t.Fatalf("链接归属错误：%+v %v", browse, err)
		}
	}
	scan, err := app.ScanRecoveryCandidates(ctx, RecoveryScanRequest{Path: root, MaxDepth: 3})
	if err != nil || lists.Load() != 2 || reads.Load() != 1 || scan.Matched != 3 || len(scan.Items) != 4 {
		t.Fatalf("应复用清单并匹配独立文件和子目录：%+v %v", scan, err)
	}
	want := map[string]string{"broken": "error", "broken/clip": "matched", "mixed/free": "matched", "mixed/sub": "matched"}
	for _, item := range scan.Items {
		rel, _ := filepath.Rel(root, item.Path)
		rel = filepath.ToSlash(rel)
		if want[rel] != item.Status {
			t.Fatalf("意外的候选或状态：%+v", item)
		}
		delete(want, rel)
		if rel == "broken" {
			if !strings.Contains(item.Reason, "non-regular") || len(item.Preview.Matches) > 0 {
				t.Fatalf("非普通文件未阻止匹配：%+v", item)
			}
			if _, err := scanRecoveryPath(item.Path); err == nil || !strings.Contains(err.Error(), "non-regular") {
				t.Fatalf("直接预览与扫描不一致：%v", err)
			}
		}
	}
	if len(want) > 0 {
		t.Fatalf("漏掉候选：%v", want)
	}
	batch, err := app.RecoverFolders(ctx, RecoveryBatchRequest{Items: []RecoveryBatchItemRequest{{
		Path: filepath.Join(root, "mixed", "free"), SiteID: "fixture", TorrentID: "1", ExpectedInfoHash: strings.Repeat("0", 40),
	}}})
	if err != nil || batch.Failed != 1 || !strings.Contains(batch.Items[0].Error, "expected_info_hash") || lists.Load() != 2 {
		t.Fatalf("批量执行未在访问任务前拒绝变更的种子：%+v %v", batch, err)
	}
	down.Store(true)
	app.invalidateQBPoll("abc")
	browse, err := app.BrowseFiles(ctx, FileBrowseRequest{Path: root})
	if err != nil || browse.QBConnected || browse.QBError == "" || len(browse.Entries) == 0 {
		t.Fatalf("qB 故障时应保留磁盘条目及诊断：%+v %v", browse, err)
	}
	if _, err := app.ScanRecoveryCandidates(ctx, RecoveryScanRequest{Path: root}); err == nil || !strings.Contains(err.Error(), "abc") {
		t.Fatalf("清单故障时不应将已归属文件当作候选：%v", err)
	}
}

type scanReadFS struct {
	fs.FS
	reads map[string]int
	fail  string
}

func (disk scanReadFS) ReadDir(name string) ([]fs.DirEntry, error) {
	disk.reads[name]++
	if name == disk.fail {
		return nil, fs.ErrPermission
	}
	return fs.ReadDir(disk.FS, name)
}

// TestRecoveryScanPruning 验证满额后仍收齐目标子树，但不打开其他目录；读取失败不得产生残缺匹配。
func TestRecoveryScanPruning(t *testing.T) {
	root := t.TempDir()
	writeBrowseFile(t, root, "a/deep/nested/file")
	writeBrowseFile(t, root, "a/clip")
	writeBrowseFile(t, root, "b/unused/file")
	disk := scanReadFS{FS: os.DirFS(root), reads: map[string]int{}}
	candidates, truncated, err := buildRecoveryScanCandidates(t.Context(), disk, root, 3, 1, &qbFileSnapshot{})
	if err != nil || !truncated || len(candidates) != 1 || len(candidates[0].target.DiskFiles) != 2 || disk.reads["a/deep/nested"] != 1 || disk.reads["b"] != 0 {
		t.Fatalf("目录剪枝或大小收集异常：%v %+v %v", disk.reads, candidates, err)
	}
	disk.fail = "a/deep"
	candidates, _, err = buildRecoveryScanCandidates(t.Context(), disk, root, 1, 1, &qbFileSnapshot{})
	if err != nil || len(candidates) != 1 || !errors.Is(candidates[0].err, fs.ErrPermission) {
		t.Fatalf("未传播子目录读取错误：%+v %v", candidates, err)
	}
}

// TestRecoveryScanIndexValidation 在启动校验后插入待建索引，后续候选应继续使用本轮的校验结果。
func TestRecoveryScanIndexValidation(t *testing.T) {
	root := t.TempDir()
	for i := range 8 {
		writeBrowseFile(t, root, fmt.Sprintf("clip%d", i))
	}
	var app *App
	var lists atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/torrents/info":
			if lists.Add(1) == 1 {
				if err := app.store.SaveTorrentFile(r.Context(), storage.TorrentFileRecord{SiteID: "fixture", TorrentID: "pending", Data: []byte("pending")}); err != nil {
					t.Error(err)
				}
			}
			fmt.Fprint(w, "[]")
		case "/api/v2/torrents/categories":
			fmt.Fprint(w, "{}")
		default:
			fmt.Fprint(w, "/")
		}
	}))
	t.Cleanup(srv.Close)
	app, _ = recoveryTestApp(t, srv.URL)
	if _, err := app.store.UpsertTorrents(t.Context(), []storage.TorrentRecord{{SiteID: "fixture", TorrentID: "pending", Title: "pending"}}); err != nil {
		t.Fatal(err)
	}
	req := RecoveryScanRequest{Path: root}
	result, err := app.ScanRecoveryCandidates(t.Context(), req)
	if err != nil || len(result.Items) != 8 {
		t.Fatalf("扫描未完成：%+v %v", result, err)
	}
	for _, item := range result.Items {
		if item.Status != "none" {
			t.Fatalf("循环中重复校验了大小索引：%+v", item)
		}
	}
	if _, err := app.ScanRecoveryCandidates(t.Context(), req); err == nil || !strings.Contains(err.Error(), "incomplete") || lists.Load() != 1 {
		t.Fatalf("下轮启动时应重新校验：%v", err)
	}
	if _, err := app.PreviewRecovery(t.Context(), RecoveryPreviewRequest{Path: filepath.Join(root, "clip0"), SearchMode: RecoverySearchDatabase}); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("独立预览应检查索引：%v", err)
	}
}

// TestRecoveryScanSiteFailure 验证缺少站点 Cookie 时扫描结果保留站点及失败原因。
func TestRecoveryScanSiteFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/info") {
			fmt.Fprint(w, "[]")
			return
		}
		fmt.Fprint(w, "{}")
	}))
	t.Cleanup(srv.Close)
	app, path := recoveryTestApp(t, srv.URL)
	app.sites["fixture"] = runtimeSite{ID: "fixture", BaseURL: "https://fixture.invalid/"}
	scan, err := app.ScanRecoveryCandidates(t.Context(), RecoveryScanRequest{Path: filepath.Dir(path), SearchMode: RecoverySearchSite, SiteIDs: []string{"fixture"}})
	if err != nil || len(scan.Items) != 1 {
		t.Fatalf("扫描失败：%+v %v", scan, err)
	}
	item := scan.Items[0]
	if item.Status != "error" || !strings.Contains(item.Reason, "fixture") || !strings.Contains(item.Reason, "no cookies") || len(item.Preview.SearchAttempts) != 1 {
		t.Fatalf("站点故障被掩盖：%+v", item)
	}
}

// TestDeleteQBFileAlias 验证从联接目录发起单文件删除及不同目录硬链接均命中共享保护。
func TestDeleteQBFileAlias(t *testing.T) {
	for _, kind := range []string{"目录联接", "硬链接"} {
		t.Run(kind, func(t *testing.T) {
			real := t.TempDir()
			clip := writeBrowseFile(t, real, "clip")
			alias := filepath.Join(t.TempDir(), "alias")
			if kind == "目录联接" {
				makeBrowseLink(t, real, alias)
			} else {
				alias = t.TempDir()
				if err := os.Link(clip, filepath.Join(alias, "clip")); err != nil {
					t.Fatal(err)
				}
			}
			a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v2/torrents/info":
					_ = json.NewEncoder(w).Encode([]qbittorrent.TorrentInfo{{Hash: a, SavePath: alias, AddedOn: 1}, {Hash: b, SavePath: real, ContentPath: clip}})
				case "/api/v2/torrents/files":
					fmt.Fprint(w, `[{"index":0,"name":"clip","size":4,"progress":1,"priority":1,"piece_range":[0,0]},{"index":1,"name":"keep","size":5,"priority":1,"piece_range":[1,1]}]`)
				default:
					t.Errorf("共享文件不应触发写操作：%s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(srv.Close)
			app, _ := recoveryTestApp(t, srv.URL)
			index := 0
			_, err := app.UpdateQBFiles(t.Context(), a, QBFileRequest{Action: "delete", Files: []QBFileChange{{Index: &index, Name: "clip", Size: 4}}})
			if err == nil || !strings.Contains(err.Error(), "另一 qB 任务") {
				t.Fatalf("共享保护未生效：%v", err)
			}
			if data, err := os.ReadFile(clip); err != nil || string(data) != "data" {
				t.Fatalf("目标被修改：%v", err)
			}
		})
	}
}

// TestSingleFileDeleteDuringManualAdd 在初检之后插入另一哈希，最终核验必须等待新任务可见。
func TestSingleFileDeleteDuringManualAdd(t *testing.T) {
	root := t.TempDir()
	clip := writeBrowseFile(t, root, "clip")
	data := []byte("d4:infod6:lengthi4e4:name4:clip12:piece lengthi16384e6:pieces20:01234567890123456789ee")
	meta, err := qbittorrent.ParseTorrentMetadata(data)
	if err != nil {
		t.Fatal(err)
	}
	oldHash, newHash := strings.Repeat("a", 40), meta.Hashes.V1
	changing, added := make(chan struct{}), make(chan struct{})
	var skipped, submitted, visible atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/torrents/info":
			tasks := []qbittorrent.TorrentInfo{{Hash: oldHash, SavePath: root, State: "stoppedUP", AddedOn: 1}}
			if r.URL.Query().Get("hashes") == newHash && submitted.Load() && !visible.Load() {
				// qB 的添加响应可能先于任务首次可见，模拟第一次查询仍为空。
				select {
				case <-added:
					visible.Store(true)
				default:
					close(added)
				}
			}
			if visible.Load() {
				tasks = append(tasks, qbittorrent.TorrentInfo{Hash: newHash, SavePath: root, AddedOn: 2})
			}
			_ = json.NewEncoder(w).Encode(tasks)
		case "/api/v2/torrents/files":
			if r.URL.Query().Get("hash") == newHash {
				fmt.Fprint(w, `[{"name":"clip","size":4}]`)
				return
			}
			priority := 1
			if skipped.Load() {
				priority = 0
			}
			fmt.Fprintf(w, `[{"index":0,"name":"clip","size":4,"progress":1,"priority":%d,"piece_range":[0,0]},{"index":1,"name":"keep","size":5,"priority":1,"piece_range":[1,1]}]`, priority)
		case "/api/v2/torrents/filePrio":
			close(changing)
			select {
			case <-added:
				skipped.Store(true)
			case <-r.Context().Done():
				return
			}
		case "/api/v2/torrents/add":
			submitted.Store(true)
			fmt.Fprintf(w, `{"success_count":1,"added_torrent_ids":["%s"]}`, newHash)
		case "/api/v2/torrents/properties":
			fmt.Fprint(w, "{}")
		default:
			t.Errorf("不应进入删除后的校验：%s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	app, _ := recoveryTestApp(t, srv.URL)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := app.store.UpsertTorrents(ctx, []storage.TorrentRecord{{SiteID: "fixture", TorrentID: "1", Title: "clip"}}); err != nil {
		t.Fatal(err)
	}
	if err := app.store.SaveTorrentFile(ctx, storage.TorrentFileRecord{SiteID: "fixture", TorrentID: "1", InfoHashV1: newHash, Data: data}); err != nil {
		t.Fatal(err)
	}
	deleted := make(chan error, 1)
	go func() {
		index := 0
		_, err := app.UpdateQBFiles(ctx, oldHash, QBFileRequest{Action: "delete", Files: []QBFileChange{{Index: &index, Name: "clip", Size: 4}}})
		deleted <- err
	}()
	select {
	case <-changing:
	case err := <-deleted:
		t.Fatalf("初检失败：%v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	result, err := app.SendTorrentDownload(ctx, ManualDownloadRequest{SiteID: "fixture", TorrentID: "1"})
	if err != nil || result.Status != "sent" {
		t.Fatalf("手动添加失败：%+v %v", result, err)
	}
	select {
	case err := <-deleted:
		if err == nil || !strings.Contains(err.Error(), "另一 qB 任务") {
			t.Fatalf("没有拦截跨哈希共享删除：%v", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if data, err := os.ReadFile(clip); err != nil || string(data) != "data" {
		t.Fatalf("共享文件被修改：%v", err)
	}
}
