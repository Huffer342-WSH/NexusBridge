//go:build localqb

package tests

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"nexusbridge/internal/core"
)

// TestLocalQBRecovery 保留文件移除任务，使用真实大小索引恢复并经 qB 校验后重新做种。
func TestLocalQBRecovery(t *testing.T) {
	q := testInstance(t, "CLIENT")
	pack := makePack(t, q, "Recovery", map[string]int{"movie.mp4": 786432, "sub/zh.srt": 262144})
	pack.startSeed(t, q)
	app, _ := localApp(t, q, pack)
	pack.removeKeepingFiles(t, q)
	ctx := t.Context()
	target := filepath.Join(q.save, pack.name)
	preview, err := app.PreviewRecovery(ctx, core.RecoveryPreviewRequest{Path: target, SearchMode: core.RecoverySearchDatabase})
	if err != nil || len(preview.Matches) != 1 || preview.Matches[0].InfoHashV1 != pack.hash || preview.Source != "database" {
		t.Fatalf("本地索引未返回唯一正确哈希：%v", err)
	}
	req := core.RecoveryRequest{Path: target, SearchMode: core.RecoverySearchDatabase, ExpectedInfoHash: strings.Repeat("0", 40)}
	if _, err := app.RecoverFolder(ctx, req); err == nil || !strings.Contains(err.Error(), "expected_info_hash") {
		t.Fatalf("未拒绝预览哈希不匹配：%v", err)
	}
	req.ExpectedInfoHash = strings.ToUpper(preview.Matches[0].InfoHashV1)
	result, err := app.RecoverFolder(ctx, req)
	if err != nil || result.QBStatus.Hash != pack.hash || result.VerificationStatus != "verified" || !result.Started || result.RecheckAttempts < 1 {
		t.Fatalf("恢复后未按原哈希校验并启动：%s %s %v", result.VerificationStatus, result.VerificationError, err)
	}
	waitLocal(t, "恢复后重新做种", func() bool {
		item, ok, err := q.FindTorrentByHash(ctx, pack.hash)
		return err == nil && ok && item.Progress == 1 && strings.HasSuffix(item.State, "UP") && !strings.HasPrefix(item.State, "stopped") && !strings.HasPrefix(item.State, "checking")
	})
	files := pack.filesAt(t, q)
	for name, data := range pack.files {
		f, ok := files[name]
		if !ok || f.Progress != 1 || f.Size != int64(len(data)) {
			t.Fatalf("恢复后的文件映射错误：%s", name)
		}
		pack.checkDisk(t, q, name)
	}
}

// TestLocalQBRecoveryURL 使用单文件目标验证 URL 只下载一次，直接映射的文件也要校验。
func TestLocalQBRecoveryURL(t *testing.T) {
	q := testInstance(t, "CLIENT")
	pack := makePack(t, q, "URL", map[string]int{"clip.mp4": 512})
	pack.track(t, q)
	var downloads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		downloads.Add(1)
		_, _ = w.Write(pack.data)
	}))
	defer srv.Close()
	app, _ := localApp(t, q, pack)
	result, err := app.RecoverFolder(t.Context(), core.RecoveryRequest{
		Path: filepath.Join(q.save, pack.name, "clip.mp4"), TorrentURL: strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/movie.torrent", ExpectedInfoHash: pack.hash,
	})
	if err != nil || downloads.Load() != 1 || !result.Started || result.VerificationStatus != "verified" {
		t.Fatalf("URL 恢复失败，下载 %d 次，校验 %d 次：%s %v", downloads.Load(), result.RecheckAttempts, result.VerificationError, err)
	}
	pack.checkDisk(t, q, "clip.mp4")
}

// TestLocalQBRecoveryTiny 验证单分片任务能快速完成校验，同尺寸损坏数据不会因跳过初检而启动。
func TestLocalQBRecoveryTiny(t *testing.T) {
	q := testInstance(t, "CLIENT")
	for _, corrupt := range []bool{false, true} {
		name := "Tiny"
		if corrupt {
			name = "Damaged"
		}
		t.Run(name, func(t *testing.T) {
			pack := makePack(t, q, name, map[string]int{"tiny.mp4": 512})
			pack.track(t, q)
			app, h := localApp(t, q, pack)
			target := filepath.Join(q.save, name)
			path := filepath.Join(target, "tiny.mp4")
			data := pack.files["tiny.mp4"]
			if corrupt {
				data = bytes.Repeat([]byte{0}, len(data))
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			result, err := app.RecoverFolder(t.Context(), core.RecoveryRequest{Path: target, SearchMode: core.RecoverySearchDatabase})
			if err != nil {
				t.Fatal(err)
			}
			endpoint := "/api/qb/recovery/" + pack.hash + "/action"
			if !corrupt {
				if !result.Started || result.VerificationStatus != "verified" || result.CanDelete || result.CanStart {
					t.Fatalf("极小文件未通过校验：%+v", result)
				}
				if err := q.StopTorrents(t.Context(), []string{pack.hash}); err != nil {
					t.Fatal(err)
				}
				waitLocal(t, "普通做种任务暂停", func() bool {
					item, ok, err := q.FindTorrentByHash(t.Context(), pack.hash)
					return err == nil && ok && (item.State == "stoppedUP" || item.State == "pausedUP")
				})
				requestJSON(t, h, "POST", endpoint, core.RecoveryActionRequest{Action: "delete"}, 409, nil)
				return
			}
			if result.Started || result.VerificationStatus != "failed" || !result.CanStart || !result.CanDelete || result.QBStatus.Progress >= 1 {
				t.Fatalf("损坏任务未保留待处置：%+v", result)
			}
			requestJSON(t, h, "POST", endpoint, core.RecoveryActionRequest{Action: "delete"}, 200, nil)
			waitLocal(t, "移除损坏任务", func() bool {
				_, found, err := q.FindTorrentByHash(t.Context(), pack.hash)
				return err == nil && !found
			})
			if _, err := app.ControlRecoveryTorrent(t.Context(), pack.hash, "start"); !errors.Is(err, core.ErrRecoveryNotPending) {
				t.Fatalf("恢复处置被重复使用：%v", err)
			}
			if !bytes.Equal(readFixtureFile(t, path), data) {
				t.Fatal("删除恢复任务不应修改数据")
			}
		})
	}
}
