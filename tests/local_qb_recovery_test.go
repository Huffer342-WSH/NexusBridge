//go:build localqb

package tests

import (
	"path/filepath"
	"strings"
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
	result, err := app.RecoverFolder(ctx, core.RecoveryRequest{Path: target, SearchMode: core.RecoverySearchDatabase})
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
