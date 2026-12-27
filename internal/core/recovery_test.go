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
	"sync/atomic"
	"testing"
	"time"

	"nexusbridge/internal/config"
	"nexusbridge/internal/qbittorrent"
)

func recoveryTestApp(t *testing.T, url string) (*App, string) {
	t.Helper()
	cfg := config.Default()
	cfg.SitesDir = t.TempDir()
	cfg.Storage.Path = filepath.Join(t.TempDir(), "recovery.db")
	cfg.QBittorrent = config.QBittorrentConfig{URL: url, AuthMode: "api_key", APIKey: "fixture"}
	app, err := NewApp(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	path := filepath.Join(t.TempDir(), "clip")
	if err := os.WriteFile(path, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	return app, path
}

// TestRecoveryPureV2 验证相同大小的纯 v2 文件既不会入选，也不会以无匹配掩盖 URL 错误。
func TestRecoveryPureV2(t *testing.T) {
	data := []byte("d4:infod9:file treed4:clipd0:d6:lengthi4e11:pieces root32:01234567890123456789012345678901eee12:meta versioni2e4:name4:clip12:piece lengthi16384eee")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(data) }))
	defer srv.Close()
	app, path := recoveryTestApp(t, srv.URL)
	target, err := scanRecoveryPath(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"database", "site_search"} {
		if _, _, matched, err := app.recoveryMatchData(target, data, Torrent{}, source); err != nil || matched {
			t.Fatalf("%s 不应选中纯 v2：%v", source, err)
		}
	}
	if _, err := app.PreviewRecovery(t.Context(), RecoveryPreviewRequest{Path: path, TorrentURL: srv.URL}); err == nil || !strings.Contains(err.Error(), "pure v2") {
		t.Fatalf("URL 预览应明确拒绝纯 v2：%v", err)
	}
}

// TestRecoveryURLAndPendingControl 通过回环 HTTP 验证 URL 绑定、同哈希互斥和启动失败后的单次处置。
func TestRecoveryURLAndPendingControl(t *testing.T) {
	t.Run("手动启动", func(t *testing.T) { testRecoveryPendingControl(t, false) })
	t.Run("任务消失后重新添加", func(t *testing.T) { testRecoveryPendingControl(t, true) })
}

func testRecoveryPendingControl(t *testing.T, disappear bool) {
	data := []byte("d4:infod6:lengthi4e4:name4:clip12:piece lengthi16384e6:pieces20:01234567890123456789ee")
	meta, err := qbittorrent.ParseTorrentMetadata(data)
	if err != nil {
		t.Fatal(err)
	}
	hash := meta.Hashes.V1
	var downloads, adds, starts atomic.Int32
	var checking, running, missing atomic.Bool
	recheck := make(chan struct{})
	resume := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/clip.torrent":
			downloads.Add(1)
			_, _ = w.Write(data)
		case "/api/v2/torrents/info":
			if adds.Load() == 0 || missing.Load() {
				fmt.Fprint(w, "[]")
				return
			}
			item := qbittorrent.TorrentInfo{Hash: hash, State: "pausedUP", AddedOn: 1, Progress: 1}
			if checking.Swap(false) {
				item.State = "checkingUP"
			}
			if running.Load() {
				item.State = "uploading"
			}
			_ = json.NewEncoder(w).Encode([]qbittorrent.TorrentInfo{item})
		case "/api/v2/torrents/add":
			adds.Add(1)
			fmt.Fprint(w, "Ok.")
		case "/api/v2/torrents/files":
			fmt.Fprint(w, `[{"name":"clip","size":4}]`)
		case "/api/v2/torrents/properties":
			fmt.Fprint(w, `{"pieces_num":1,"pieces_have":1}`)
		case "/api/v2/torrents/recheck":
			close(recheck)
			select {
			case <-resume:
			case <-r.Context().Done():
			}
			checking.Store(true)
		case "/api/v2/torrents/start":
			if starts.Add(1) == 1 {
				http.Error(w, "start failed", 500)
			}
		case "/api/v2/torrents/stop", "/api/v2/torrents/setCategory":
		default:
			t.Errorf("意外请求 %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	app, path := recoveryTestApp(t, srv.URL)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	req := RecoveryRequest{Path: path, TorrentURL: srv.URL + "/clip.torrent", Category: "test", ExpectedInfoHash: strings.Repeat("0", 40)}
	if _, err := app.RecoverFolder(ctx, req); err == nil || !strings.Contains(err.Error(), "expected_info_hash") || adds.Load() != 0 || downloads.Load() != 1 {
		t.Fatalf("不匹配时不应添加或重复下载：%v", err)
	}
	req.ExpectedInfoHash = strings.ToUpper(hash)
	done := make(chan error, 1)
	go func() {
		result, err := app.RecoverFolder(ctx, req)
		if err == nil && (result.VerificationStatus != "start_failed" || !result.CanStart || !result.CanDelete || result.Started) {
			err = fmt.Errorf("未保留启动失败任务：%s %s", result.VerificationStatus, result.VerificationError)
		}
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("校验前意外结束：%v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case <-recheck:
	}
	blocked, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	_, controlErr := app.ControlRecoveryTorrent(blocked, strings.ToUpper(hash), "delete")
	stop()
	close(resume)
	if !errors.Is(controlErr, context.DeadlineExceeded) {
		t.Fatalf("同哈希控制未等待恢复结束：%v", controlErr)
	}
	if err := <-done; err != nil || downloads.Load() != 2 || adds.Load() != 1 {
		t.Fatalf("恢复失败或重复下载：%v，下载 %d 次，添加 %d 次", err, downloads.Load(), adds.Load())
	}
	running.Store(true)
	if _, err := app.ControlRecoveryTorrent(ctx, hash, "delete"); !errors.Is(err, ErrRecoveryNotPending) {
		t.Fatalf("运行中任务被允许删除：%v", err)
	}
	running.Store(false)
	if disappear {
		missing.Store(true)
		if _, err := app.ControlRecoveryTorrent(ctx, hash, "start"); !errors.Is(err, ErrRecoveryNotPending) {
			t.Fatalf("任务消失后仍允许启动：%v", err)
		}
		missing.Store(false)
	} else if _, err := app.ControlRecoveryTorrent(ctx, hash, "start"); err != nil || starts.Load() != 2 {
		t.Fatalf("手动启动失败：%v", err)
	}
	if _, err := app.ControlRecoveryTorrent(ctx, hash, "delete"); !errors.Is(err, ErrRecoveryNotPending) {
		t.Fatalf("已失效的登记仍可使用：%v", err)
	}
}

// TestRecoveryOwnershipAndReplacement 验证添加与跨哈希删除互斥，长校验不阻塞删除核验，且替换后不再写入。
func TestRecoveryOwnershipAndReplacement(t *testing.T) {
	data := []byte("d4:infod6:lengthi4e4:name4:clip12:piece lengthi16384e6:pieces20:01234567890123456789ee")
	meta, err := qbittorrent.ParseTorrentMetadata(data)
	if err != nil {
		t.Fatal(err)
	}
	hash, other := meta.Hashes.V1, strings.Repeat("b", 40)
	var root string
	var added atomic.Bool
	var polls, checks atomic.Int32
	adding, allowAdd := make(chan struct{}), make(chan struct{})
	checking, allowCheck := make(chan struct{}), make(chan struct{})
	deletionRead := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/clip.torrent":
			_, _ = w.Write(data)
		case "/api/v2/torrents/info":
			requested := r.URL.Query().Get("hashes")
			if requested == other {
				select {
				case deletionRead <- struct{}{}:
				default:
				}
			}
			tasks := []qbittorrent.TorrentInfo{{Hash: other, SavePath: root, AddedOn: 3}}
			if added.Load() {
				item := qbittorrent.TorrentInfo{Hash: hash, SavePath: root, AddedOn: 1, State: "stoppedDL", AmountLeft: 4}
				if requested == hash && checks.Load() > 0 {
					if polls.Add(1) == 1 {
						item.State = "checkingDL"
					} else {
						item.AddedOn = 2
					}
				}
				tasks = append(tasks, item)
			}
			_ = json.NewEncoder(w).Encode(tasks)
		case "/api/v2/torrents/add":
			close(adding)
			select {
			case <-allowAdd:
			case <-r.Context().Done():
				return
			}
			added.Store(true)
			fmt.Fprintf(w, `{"success_count":1,"added_torrent_ids":["%s"]}`, hash)
		case "/api/v2/torrents/files":
			fmt.Fprint(w, `[{"name":"clip","size":4}]`)
		case "/api/v2/torrents/setCategory":
		case "/api/v2/torrents/recheck":
			if checks.Add(1) == 1 {
				close(checking)
				select {
				case <-allowCheck:
				case <-r.Context().Done():
					return
				}
			}
		default:
			t.Errorf("不允许删除共享文件或操作替换任务：%s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	app, path := recoveryTestApp(t, srv.URL)
	root = filepath.Dir(path)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	recovered, deleted := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := app.RecoverFolder(ctx, RecoveryRequest{Path: path, TorrentURL: srv.URL + "/clip.torrent", Category: "test"})
		recovered <- err
	}()
	select {
	case <-adding:
	case err := <-recovered:
		t.Fatalf("添加前中断：%v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	go func() { deleted <- app.DeleteQBTorrent(ctx, other, true) }()
	select {
	case <-deletionRead:
		t.Fatal("添加期间进入了跨哈希删除检查")
	case <-time.After(150 * time.Millisecond):
	}
	close(allowAdd)
	select {
	case <-checking:
	case err := <-recovered:
		t.Fatalf("校验前中断：%v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case err := <-deleted:
		if !errors.Is(err, ErrQBDeleteFilesBlocked) || !strings.Contains(err.Error(), "另一 qB 任务") {
			t.Fatalf("未拦截共享删除：%v", err)
		}
	case <-ctx.Done():
		t.Fatal("长校验占用了归属锁")
	}
	close(allowCheck)
	select {
	case err := <-recovered:
		if !errors.Is(err, errRecoveryTorrentReplaced) || checks.Load() != 1 {
			t.Fatalf("替换后没有立即终止：%v", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := app.ControlRecoveryTorrent(ctx, hash, "start"); !errors.Is(err, ErrRecoveryNotPending) {
		t.Fatalf("替换任务获得处置授权：%v", err)
	}
}
