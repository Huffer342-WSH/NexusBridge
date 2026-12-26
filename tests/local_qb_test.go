//go:build localqb

package tests

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"

	"nexusbridge/internal/config"
	"nexusbridge/internal/core"
	"nexusbridge/internal/qbittorrent"
	httpserver "nexusbridge/internal/server"
	"nexusbridge/internal/storage"
)

// localQB 只连接本次运行的回环实例，并向 WebAPI 核对下载根目录。
type localQB struct {
	*qbittorrent.Client
	cfg  config.QBittorrentConfig
	save string
	peer string
	http *http.Client
}

func testInstance(t *testing.T, role string) *localQB {
	t.Helper()
	get := func(key string) string { return os.Getenv("NB_TEST_" + role + "_" + key) }
	root := os.Getenv("NB_TEST_ROOT")
	rel, err := filepath.Rel(mustAbs(t, "output"), root)
	if err != nil || !filepath.IsLocal(rel) || !strings.HasPrefix(rel, "run-") || get("SAVE") != filepath.Join(root, role, "downloads") || get("PASSWORD") == "" {
		t.Fatal("需要从工程目录运行 python scripts/test.py qb")
	}
	port, err := strconv.Atoi(get("PORT"))
	if err != nil || port < 1024 || port > 65535 {
		t.Fatal("无效测试端口")
	}
	address := fmt.Sprintf("http://127.0.0.1:%d", port)
	client, err := qbittorrent.New(qbittorrent.Config{AuthMode: "uid", URL: address, Username: "admin", Password: get("PASSWORD")})
	if err != nil {
		t.Fatal(err)
	}
	path, err := client.GetDefaultSavePath(t.Context())
	if err != nil {
		t.Fatalf("%s qB 登录及默认路径查询失败：%v", role, err)
	}
	if filepath.Clean(path) != get("SAVE") {
		t.Fatalf("拒绝访问测试目录以外的 qB 实例")
	}
	peerPort, err := strconv.Atoi(get("PEER"))
	if err != nil || peerPort < 1024 || peerPort > 65535 {
		t.Fatal("无效的回环传输端口")
	}
	jar, _ := cookiejar.New(nil)
	qb := &localQB{
		Client: client, save: get("SAVE"), peer: fmt.Sprintf("127.0.0.1:%d", peerPort),
		cfg:  config.QBittorrentConfig{AuthMode: "uid", URL: address, Username: "admin", Password: get("PASSWORD"), AutoSync: true, SyncIntervalSeconds: 2},
		http: &http.Client{Jar: jar, Timeout: 5 * time.Second},
	}
	qb.post(t, "auth/login", url.Values{"username": {"admin"}, "password": {get("PASSWORD")}})
	return qb
}

func mustAbs(t *testing.T, path string) string {
	t.Helper()
	p, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (q *localQB) post(t *testing.T, endpoint string, form url.Values) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, q.cfg.URL+"/api/v2/"+endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Referer", q.cfg.URL+"/")
	req.Header.Set("Origin", q.cfg.URL)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := q.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		t.Fatalf("%s HTTP %d", endpoint, resp.StatusCode)
	}
}

// localPack 是按固定片长生成的私有多文件种子，既不含 tracker，也不需要站点凭据。
type localPack struct {
	data  []byte
	hash  string
	name  string
	files map[string][]byte
}

func makePack(t *testing.T, seed *localQB, name string, sizes map[string]int) localPack {
	t.Helper()
	files := make(map[string][]byte, len(sizes))
	for filename, size := range sizes {
		files[filename] = bytes.Repeat([]byte(filename), size/len(filename)+1)[:size]
	}
	return makeMediaPack(t, seed, name, files)
}

// makeMediaPack 用指定内容生成独立的私有种子，便于真实解码图片与视频。
func makeMediaPack(t *testing.T, seed *localQB, name string, files map[string][]byte) localPack {
	t.Helper()
	pack := localPack{name: name, files: files}
	root := filepath.Join(seed.save, name)
	for filename, data := range files {
		path := filepath.Join(root, filepath.FromSlash(filename))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	private := true
	info := metainfo.Info{Private: &private, PieceLength: 16384}
	if err := info.BuildFromFilePath(root); err != nil {
		t.Fatal(err)
	}
	encoded, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	meta := metainfo.MetaInfo{InfoBytes: encoded}
	var buf bytes.Buffer
	if err = meta.Write(&buf); err != nil {
		t.Fatal(err)
	}
	pack.data = buf.Bytes()
	pack.hash = meta.HashInfoBytes().HexString()
	return pack
}

func (pack localPack) add(t *testing.T, q *localQB, stopped bool) {
	t.Helper()
	result, err := q.AddTorrentFileVerifiedResult(t.Context(), qbittorrent.AddOptions{Data: pack.data, Name: "fixture.torrent", SavePath: q.save, Paused: stopped})
	if err != nil || !result.Added || result.Torrent.Hash != pack.hash {
		t.Fatalf("添加测试种子失败：%v，新增=%t", err, result.Added)
	}
	pack.track(t, q)
}

func (pack localPack) track(t *testing.T, q *localQB) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		_, found, err := q.FindTorrentByHash(ctx, pack.hash)
		if err != nil {
			t.Errorf("清理前查询：%v", err)
			return
		}
		if found {
			if err = q.DeleteTorrents(ctx, []string{pack.hash}, false); err != nil {
				t.Errorf("仅清理本次任务：%v", err)
			}
		}
	})
}

func waitLocal(t *testing.T, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(120 * time.Millisecond)
	}
	t.Fatalf("等待超时：%s", what)
}

func (pack localPack) filesAt(t *testing.T, q *localQB) map[string]qbittorrent.TorrentContent {
	t.Helper()
	files, err := q.GetTorrentContents(t.Context(), pack.hash, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]qbittorrent.TorrentContent{}
	for _, f := range files {
		out[strings.TrimPrefix(f.Name, pack.name+"/")] = f
	}
	return out
}

func (pack localPack) startSeed(t *testing.T, q *localQB) {
	t.Helper()
	pack.add(t, q, false)
	waitLocal(t, "做种端完成校验", func() bool {
		item, found, err := q.FindTorrentByHash(t.Context(), pack.hash)
		return err == nil && found && item.Progress == 1 && strings.HasSuffix(item.State, "UP")
	})
}

func (pack localPack) checkDisk(t *testing.T, q *localQB, names ...string) {
	t.Helper()
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(q.save, pack.name, filepath.FromSlash(name)))
		if err != nil || !bytes.Equal(data, pack.files[name]) {
			t.Fatalf("文件内容不完整 %s：%v", name, err)
		}
	}
}

// localApp 使用独立 SQLite、内置合成站点和真实的 NexusBridge 路由。
func localApp(t *testing.T, q *localQB, pack localPack) (*core.App, http.Handler) {
	t.Helper()
	return localAppWithCover(t, q, pack, "")
}

func localAppWithCover(t *testing.T, q *localQB, pack localPack, coverURL string) (*core.App, http.Handler) {
	t.Helper()
	const siteURL = "http://127.0.0.1:1"
	cfg := fixtureSiteConfig(t, siteURL)
	cfg.QBittorrent = q.cfg
	store, err := storage.OpenSQLite(t.Context(), cfg.Storage.Path)
	if err != nil {
		t.Fatal(err)
	}
	row := storage.TorrentRecord{SiteID: "test-site", TorrentID: "1", Title: pack.name, CoverURL: coverURL, DownloadURL: siteURL + "/download.php?id=1"}
	if _, err := store.UpsertTorrents(t.Context(), []storage.TorrentRecord{row}); err != nil {
		t.Fatal(err)
	}
	counts := map[int64]int{}
	for _, data := range pack.files {
		counts[int64(len(data))]++
	}
	if err = store.SaveTorrentFile(t.Context(), storage.TorrentFileRecord{SiteID: "test-site", TorrentID: "1", InfoHashV1: pack.hash, Data: pack.data, OriginalName: pack.name, SizeCounts: counts}); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	app, err := core.NewApp(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	return app, httpserver.New(cfg, app, "../webui/dist").Handler()
}

func (pack localPack) transfer(t *testing.T, seed, client *localQB, name string) {
	t.Helper()
	next := time.Time{}
	waitLocal(t, "完成本地传输 "+name, func() bool {
		if pack.filesAt(t, client)[name].Progress == 1 {
			return true
		}
		if time.Now().After(next) {
			task, _, err := client.FindTorrentByHash(t.Context(), pack.hash)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("本地传输 %s 状态=%s 进度=%.3f 可用做种端=%d", name, task.State, task.Progress, task.NumSeeds)
			client.post(t, "torrents/addPeers", url.Values{"hashes": {pack.hash}, "peers": {seed.peer}})
			seed.post(t, "torrents/addPeers", url.Values{"hashes": {pack.hash}, "peers": {client.peer}})
			next = time.Now().Add(5 * time.Second)
		}
		return false
	})
}

// removeKeepingFiles 只移除当前测试哈希，等待 qB 回读确认后核验磁盘内容。
func (pack localPack) removeKeepingFiles(t *testing.T, q *localQB) {
	t.Helper()
	if err := q.DeleteTorrents(t.Context(), []string{pack.hash}, false); err != nil {
		t.Fatal(err)
	}
	waitLocal(t, "仅移除任务", func() bool {
		_, found, err := q.FindTorrentByHash(t.Context(), pack.hash)
		return err == nil && !found
	})
	for name := range pack.files {
		pack.checkDisk(t, q, name)
	}
}
