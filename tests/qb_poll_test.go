package tests

import (
	"fmt"
	"path/filepath"
	"testing"

	"nexusbridge/internal/storage"
)

// TestQBLargeSnapshotQuery 复现多站点种子数超过 SQLite 表达式深度的场景，检查跨批次键和值。
func TestQBLargeSnapshotQuery(t *testing.T) {
	store, err := storage.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "snapshots.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var keys []storage.TorrentKey
	var records []storage.QBSnapshotRecord
	for i := 0; i < 2453; i++ {
		key := storage.TorrentKey{SiteID: fmt.Sprintf("site-%d", i%3), TorrentID: fmt.Sprint(i / 3)}
		keys = append(keys, key)
		records = append(records, storage.QBSnapshotRecord{SiteID: key.SiteID, TorrentID: key.TorrentID, Added: true, QBHash: fmt.Sprintf("%040x", i+1), Progress: 0.5, DownloadSpeed: 4096})
	}
	if err := store.SaveQBSnapshots(t.Context(), records); err != nil {
		t.Fatal(err)
	}
	got, err := store.ListQBSnapshots(t.Context(), append(keys, keys[0], storage.TorrentKey{SiteID: "unknown", TorrentID: "-1"}))
	if err != nil || len(got) != len(keys) {
		t.Fatalf("返回 %d 条，预期 %d 条：%v", len(got), len(keys), err)
	}
	for i, key := range keys {
		record := got[key]
		if record.QBHash != records[i].QBHash || !record.Added || record.Progress != 0 || record.DownloadSpeed != 0 {
			t.Fatalf("关联错位或持久化了实时字段：%+v", key)
		}
	}
}
