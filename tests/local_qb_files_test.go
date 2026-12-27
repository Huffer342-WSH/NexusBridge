//go:build localqb

package tests

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nexusbridge/internal/core"
	"nexusbridge/internal/qbittorrent"
)

func changeFor(file qbittorrent.TorrentContent) core.QBFileChange {
	return core.QBFileChange{Index: &file.Index, Name: file.Name, Size: file.Size}
}

// TestLocalQBDeleteFiles 在同一任务内核对共享分片拒绝、单文件删除和保留文件完整性。
func TestLocalQBDeleteFiles(t *testing.T) {
	q := testInstance(t, "CLIENT")
	// a 独占完整分片，b 与字幕共享最后一个分片。
	pack := makePack(t, q, "Delete", map[string]int{"a.mp4": 131072, "nested/b.mp4": 65536 + 19, "nested/c.srt": 200})
	pack.startSeed(t, q)
	app, h := localApp(t, q, pack)
	files := pack.filesAt(t, q)
	a, b, c := changeFor(files["a.mp4"]), changeFor(files["nested/b.mp4"]), changeFor(files["nested/c.srt"])
	endpoint := "/api/qb/torrents/" + pack.hash + "/files"
	stale := a
	stale.Name = "../a.mp4"
	for _, bad := range [][]core.QBFileChange{{stale}, {a, b, c}} {
		requestJSON(t, h, "POST", endpoint, core.QBFileRequest{Action: "delete", Files: bad}, 400, nil)
	}
	remove := func(f core.QBFileChange) error {
		_, err := app.UpdateQBFiles(t.Context(), pack.hash, core.QBFileRequest{Action: "delete", Files: []core.QBFileChange{f}})
		return err
	}
	if err := remove(b); err == nil || !strings.Contains(err.Error(), "共享分片") {
		t.Fatalf("未拦截共享分片：%v", err)
	}
	item, found, err := q.FindTorrentByHash(t.Context(), pack.hash)
	if err != nil || !found || item.Progress != 1 || strings.HasPrefix(item.State, "stopped") || pack.filesAt(t, q)["nested/b.mp4"].Priority != files["nested/b.mp4"].Priority {
		t.Fatalf("拒绝删除前不应改变任务：%s %v", item.State, err)
	}
	pack.checkDisk(t, q, "a.mp4", "nested/b.mp4", "nested/c.srt")

	path := filepath.Join(q.save, pack.name, "a.mp4")
	linked := filepath.Join(t.TempDir(), "kept.mp4")
	if err := os.Link(path, linked); err != nil {
		t.Fatal(err)
	}
	if err := remove(a); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("删除目标仍存在或不可访问：%v", err)
	}
	if !bytes.Equal(readFixtureFile(t, linked), pack.files["a.mp4"]) {
		t.Fatal("误伤其他硬链接")
	}
	waitLocal(t, "校验后恢复做种并保留文件选择", func() bool {
		item, ok, err := q.FindTorrentByHash(t.Context(), pack.hash)
		if err != nil || !ok || !strings.HasSuffix(item.State, "UP") || strings.HasPrefix(item.State, "stopped") || strings.HasPrefix(item.State, "checking") {
			return false
		}
		after := pack.filesAt(t, q)
		return len(after) == 3 && after["a.mp4"].Priority == 0 && after["nested/b.mp4"].Priority > 0 && after["nested/b.mp4"].Progress == 1
	})
	pack.checkDisk(t, q, "nested/b.mp4", "nested/c.srt")
}

// TestLocalQBSharedPath 用两份不同的元数据引用同一视频，验证删除在改变优先级前被阻止。
func TestLocalQBSharedPath(t *testing.T) {
	q := testInstance(t, "CLIENT")
	pack := makePack(t, q, "Shared path", map[string]int{"shared.mp4": 65536, "keep.mp4": 49152})
	other := makePack(t, testInstance(t, "SEED"), pack.name, map[string]int{"shared.mp4": 65536, "extra.mp4": 32768})
	pack.startSeed(t, q)
	other.add(t, q, true)
	app, h := localApp(t, q, pack)
	file := pack.filesAt(t, q)["shared.mp4"]
	waitLocal(t, "第二任务的共享路径", func() bool { return other.filesAt(t, q)["shared.mp4"].Name == file.Name })
	_, err := app.UpdateQBFiles(t.Context(), pack.hash, core.QBFileRequest{Action: "delete", Files: []core.QBFileChange{changeFor(file)}})
	if err == nil || !strings.Contains(err.Error(), "另一 qB 任务") {
		t.Fatalf("没有按共享文件拒绝：%v", err)
	}
	pack.checkDisk(t, q, "shared.mp4", "keep.mp4")
	if changed := pack.filesAt(t, q)["shared.mp4"]; changed.Priority != file.Priority {
		t.Fatalf("拒绝时改变了优先级：%+v", changed)
	}
	endpoint := "/api/qb/torrents/" + pack.hash
	requestJSON(t, h, "DELETE", endpoint, map[string]bool{"delete_files": true}, 409, nil)
	for _, hash := range []string{pack.hash, other.hash} {
		if _, found, err := q.FindTorrentByHash(t.Context(), hash); err != nil || !found {
			t.Fatalf("拒绝删除后任务丢失：%s %v", hash, err)
		}
	}
	pack.checkDisk(t, q, "shared.mp4", "keep.mp4")
	requestJSON(t, h, "DELETE", endpoint, map[string]bool{"delete_files": false}, 200, nil)
	waitLocal(t, "仅移除共享任务", func() bool {
		_, found, err := q.FindTorrentByHash(t.Context(), pack.hash)
		return err == nil && !found
	})
	pack.checkDisk(t, q, "shared.mp4", "keep.mp4")
	if _, found, err := q.FindTorrentByHash(t.Context(), other.hash); err != nil || !found {
		t.Fatalf("保留文件时误删另一任务：%v", err)
	}
}

// TestLocalQBDeleteFilesExclusive 验证独占任务可交给 qB 同时移除数据。
func TestLocalQBDeleteFilesExclusive(t *testing.T) {
	q := testInstance(t, "CLIENT")
	pack := makePack(t, q, "Exclusive", map[string]int{"clip.mp4": 128})
	pack.startSeed(t, q)
	app, _ := localApp(t, q, pack)
	if err := app.DeleteQBTorrent(t.Context(), pack.hash, true); err != nil {
		t.Fatal(err)
	}
	waitLocal(t, "删除独占任务和文件", func() bool {
		_, found, err := q.FindTorrentByHash(t.Context(), pack.hash)
		_, statErr := os.Stat(filepath.Join(q.save, pack.name, "clip.mp4"))
		return err == nil && !found && errors.Is(statErr, os.ErrNotExist)
	})
}
