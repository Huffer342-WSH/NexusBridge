//go:build localqb

package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"nexusbridge/internal/core"
	"nexusbridge/internal/mihomo"
)

// localMihomoController 仅模拟对端内核，直接读取临时启动文件核对重载和单条刷新。
func localMihomoController(t *testing.T, path string) (string, *atomic.Bool) {
	t.Helper()
	var refreshed atomic.Bool
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version":
			_, _ = w.Write([]byte(`{"version":"vTest"}`))
		case "/configs":
			if r.Method == "GET" {
				_, _ = w.Write([]byte(`{"mode":"rule"}`))
				return
			}
			var body struct {
				Path string `json:"path"`
			}
			if r.Method != "PUT" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Path != "/peer/config.yaml" {
				http.Error(w, "wrong path", 400)
				return
			}
			w.WriteHeader(204)
		case "/providers/proxies/定量・Demo":
			refreshed.Store(r.Method == "PUT")
			w.WriteHeader(204)
		case "/providers/proxies", "/proxies":
			data, err := mihomo.ReadFile(path)
			if err != nil {
				t.Error(err)
				w.WriteHeader(500)
				return
			}
			inv, err := mihomo.Inspect(data)
			if err != nil {
				t.Error(err)
				w.WriteHeader(500)
				return
			}
			if r.URL.Path == "/proxies" {
				groups := map[string]any{}
				for _, name := range inv.Groups {
					groups[name] = struct{}{}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"proxies": groups})
				return
			}
			providers := map[string]any{}
			for _, p := range inv.Providers {
				nodes := []struct{}{{}, {}}
				if p.Name == "按月・Empty" {
					nodes = nil
				}
				providers[p.Name] = map[string]any{"vehicleType": "HTTP", "proxies": nodes, "updatedAt": "2026-05-01T12:00:00Z"}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"providers": providers})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(controller.Close)
	return controller.URL, &refreshed
}

// TestLocalQBWebUI 驱动实际 WebUI 和临时后端，独立核验 qB 文件选择和 Mihomo 配置。
func TestLocalQBWebUI(t *testing.T) {
	proxyDir := t.TempDir()
	t.Setenv("NEXUSBRIDGE_MIHOMO_CONFIG_DIR", proxyDir)
	controller, refreshed := localMihomoController(t, filepath.Join(proxyDir, "config.yaml"))
	seed, client := testInstance(t, "SEED"), testInstance(t, "CLIENT")
	pack := makePack(t, seed, "Local browser", map[string]int{"intro.mp4": 32768, "video/main.mp4": 65536, "video/caption.srt": 1024})
	video := catalogVideo(t, "320x180")
	independent := makeMediaPack(t, client, "Browser only", map[string][]byte{
		"sample video.mp4": video, "cover.png": catalogImage(t, 40),
	})
	independent.startSeed(t, client)
	collection := makeMediaPack(t, client, "Browser collection", map[string][]byte{
		"episode 1.mp4": video, "episode 2.mp4": video, "cover.png": catalogImage(t, 36),
	})
	collection.startSeed(t, client)
	// 单视频样本还包含封面，另建只有一个文件的任务验证零确认删盘。
	single := makeMediaPack(t, client, "Delete single", map[string][]byte{"one.png": catalogImage(t, 32)})
	single.startSeed(t, client)
	// 为文件页模拟另一个客户端移除任务，避免干扰视频目录和传输用例。
	feedback := makePack(t, client, "Browser feedback", map[string]int{"first.txt": 1024, "second.txt": 2048})
	feedback.startSeed(t, client)
	// 首次加载经过不可用的系统代理。稍后由浏览器保存可返回合成图片的手动代理。
	offline := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer offline.Close()
	t.Setenv("HTTP_PROXY", offline.URL)
	t.Setenv("HTTPS_PROXY", offline.URL)
	t.Setenv("REQUEST_METHOD", "")
	proxyURL, hits := localCoverProxy(t)
	app, handler := localAppWithCover(t, client, pack, testCoverURL)
	library := t.TempDir()
	for i, name := range []string{"part 10.mp4", "part 2.mp4"} {
		path := filepath.Join(library, name)
		if err := os.WriteFile(path, video, 0600); err != nil {
			t.Fatal(err)
		}
		when := time.Unix(1700000000+int64(i)*86400, 0)
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatal(err)
		}
	}
	lib, err := app.SaveMediaLibrary(t.Context(), "", core.MediaLibrarySaveRequest{Name: "Local browser library", Kind: core.MediaLibraryCollection, Directories: []string{library}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.ScanMediaLibrary(t.Context(), lib.ID); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_fixture" {
			_, _ = w.Write([]byte(pack.hash))
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	pack.track(t, client)
	// 合成含 E-AC-3 5.1 和跨分段时间轴字幕的真实 MKV。
	dir := t.TempDir()
	mkv := filepath.Join(dir, "compat.mkv")
	sub := filepath.Join(dir, "test.srt")
	if err := os.WriteFile(sub, []byte("1\n00:00:00,000 --> 00:00:04,000\nOpening\n\n2\n00:00:12,500 --> 00:00:17,000\nAfter seek\n"), 0600); err != nil {
		t.Fatal(err)
	}
	makeMKV := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=12:duration=18",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=12:sample_rate=48000[a];sine=frequency=880:duration=6:sample_rate=48000[b];[a][b]concat=n=2:v=0:a=1",
		"-i", sub, "-map", "0:v", "-map", "1:a", "-map", "2:s", "-map", "2:s", "-map", "2:s",
		"-metadata:s:s:0", "language=eng", "-metadata:s:s:0", "title=English", "-disposition:s:0", "default",
		"-metadata:s:s:1", "language=chi", "-metadata:s:s:1", "title=简体中文", "-disposition:s:1", "0",
		"-metadata:s:s:2", "language=chi", "-metadata:s:s:2", "title=繁體中文", "-disposition:s:2", "0",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "12", "-ac", "6", "-c:a", "eac3", "-c:s", "srt", mkv)
	if output, err := makeMKV.CombinedOutput(); err != nil {
		t.Fatalf("生成 MKV: %v %s", err, output)
	}
	otherMKV := filepath.Join(dir, "other.mkv")
	if err := os.Link(mkv, otherMKV); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "node", "node_modules/@playwright/test/cli.js", "test")
	cmd.Dir = "../webui"
	// 浏览器只需要访问 NexusBridge，不能继承两个 qB 的临时登录口令。
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "NB_TEST_SEED_") && !strings.HasPrefix(item, "NB_TEST_CLIENT_") {
			cmd.Env = append(cmd.Env, item)
		}
	}
	cmd.Env = append(cmd.Env,
		"NB_TEST_MIHOMO="+controller,
		"NB_TEST_MKV="+mkv, "NB_TEST_OTHER_MKV="+otherMKV, "NB_TEST_SUBTITLE="+sub,
		"NB_TEST_PROXY="+proxyURL, "NB_TEST_APP="+server.URL, "NB_TEST_LIBRARY="+lib.ID,
		"NB_TEST_VIDEO_HASH="+independent.hash, "NB_TEST_HASH="+pack.hash,
		"NB_TEST_COLLECTION_HASH="+collection.hash,
		"NB_TEST_FEEDBACK_HASH="+feedback.hash, "NB_TEST_SINGLE_HASH="+single.hash,
		"NB_TEST_RECOVERY_DIR="+seed.save, "NB_TEST_MANAGED_DIR="+client.save,
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Playwright: %v\n%s", err, output)
	}
	if len(output) == 0 {
		t.Fatal("未运行浏览器用例")
	}
	t.Logf("浏览器结果：%s", output)
	feedback.checkDisk(t, client, "first.txt", "second.txt")
	state, found, err := client.FindTorrentByHash(t.Context(), pack.hash)
	if err != nil || !found || !strings.HasPrefix(state.State, "stopped") {
		t.Fatalf("任务应保持暂停：%s %v", state.State, err)
	}
	files := pack.filesAt(t, client)
	if len(files) != 3 || files["intro.mp4"].Priority != 0 || files["video/main.mp4"].Priority == 0 || files["video/caption.srt"].Priority == 0 {
		t.Fatalf("界面保存的选择没有写入真实任务：%+v", files)
	}
	if hits.Load() != 1 || app.GetNetworkConfig(t.Context()).ProxyURL != proxyURL {
		t.Fatalf("保存手动代理后应该成功取图一次，实际 %d 次", hits.Load())
	}
	var proxy struct {
		Groups    []any `yaml:"proxy-groups"`
		Providers map[string]struct {
			URL      string `yaml:"url"`
			Override struct {
				Prefix  string `yaml:"additional-prefix"`
				Renames []any  `yaml:"proxy-name"`
			} `yaml:"override"`
		} `yaml:"proxy-providers"`
	}
	if err := yaml.Unmarshal(readFixtureFile(t, filepath.Join(proxyDir, "config.yaml")), &proxy); err != nil {
		t.Fatal(err)
	}
	provider := proxy.Providers["定量・Demo"]
	if !refreshed.Load() || len(proxy.Providers) != 1 || provider.URL != "https://example.invalid/updated" ||
		provider.Override.Prefix != "[定量・Demo] " || len(provider.Override.Renames) == 0 || len(proxy.Groups) == 0 {
		t.Fatal("界面导入结果与工程内实际生成的配置不一致")
	}

	// 浏览器选好文件后只启动一次传输，验证实际字节和被排除的独立分片。
	pack.startSeed(t, seed)
	if _, err := app.ControlTorrentQB(t.Context(), "test-site", "1", "start"); err != nil {
		t.Fatal(err)
	}
	pack.transfer(t, seed, client, "video/main.mp4")
	waitLocal(t, "补选的字幕完成", func() bool { return pack.filesAt(t, client)["video/caption.srt"].Progress == 1 })
	pack.checkDisk(t, client, "video/main.mp4", "video/caption.srt")
	if pack.filesAt(t, client)["intro.mp4"].Progress != 0 {
		t.Fatal("未选择的独立视频被下载")
	}
	page, err := app.ListVideos(t.Context(), core.VideoQuery{Source: "site", Refresh: true})
	if err != nil || len(page.Items) != 1 || page.Items[0].ThumbnailURL != "" || page.Items[0].CoverURL != "/api/torrents/test-site/1/cover" {
		t.Fatalf("多文件任务只完成一个视频时应仅显示站点封面：%+v %v", page, err)
	}
}

const testCoverURL = "http://images.example.invalid/poster.png"

// localCoverProxy 使用合成图片核对代理请求的目标和 Cookie 边界。
func localCoverProxy(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	var successes atomic.Int32
	picture := catalogImage(t, 8)
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		successes.Add(1)
		if r.URL.String() != testCoverURL || r.Header.Get("Cookie") != "" {
			t.Error("图片代理应收到原始目标且不携带跨站 Cookie")
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(picture)
	}))
	t.Cleanup(good.Close)
	return good.URL, &successes
}
