//go:build localqb

package tests

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"nexusbridge/internal/core"
)

func catalogImage(t *testing.T, width int) []byte {
	t.Helper()
	picture := image.NewRGBA(image.Rect(0, 0, width, 18))
	for y := 0; y < 18; y++ {
		for x := 0; x < width; x++ {
			picture.SetRGBA(x, y, color.RGBA{R: 20, G: uint8(60 + y*8), B: uint8(170 + x), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, picture); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func getCatalogCover(t *testing.T, h http.Handler, uri string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", uri, nil))
	return w
}

func catalogVideo(t *testing.T, size string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "clip.mp4")
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size="+size+":rate=12:duration=1", "-threads", "1", "-codec:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("需要支持 libx264 的 FFmpeg 生成本机测试视频：%v %s", err, out)
	}
	return readFixtureFile(t, path)
}

// TestLocalQBVideoCatalog 验证视频级去重、归属、排序、定向播放和图片优先的封面回退。
func TestLocalQBVideoCatalog(t *testing.T) {
	client := testInstance(t, "CLIENT")
	video, poster := catalogVideo(t, "320x180"), catalogImage(t, 32)
	linked := makeMediaPack(t, client, "Catalog linked", map[string][]byte{
		"clip 2.mp4": catalogVideo(t, "1280x720"), "clip 10.mp4": catalogVideo(t, "720x1280"), "art/cover.png": poster,
	})
	only := makeMediaPack(t, client, "Catalog qB only", map[string][]byte{
		"movie.mp4": video, "bad.jpg": []byte("invalid image"),
	})
	linked.startSeed(t, client)
	only.startSeed(t, client)
	app, h := localApp(t, client, linked)
	// 站点和 qB 已关联的两集同时落在库内，独立目录则含同名但不同路径的本地文件。
	local := t.TempDir()
	if err := os.WriteFile(filepath.Join(local, "movie.mp4"), video, 0600); err != nil {
		t.Fatal(err)
	}
	_, err := app.SaveMediaLibrary(t.Context(), "", core.MediaLibrarySaveRequest{
		Name: "Catalog", Kind: core.MediaLibraryCollection, Directories: []string{filepath.Join(client.save, linked.name), local},
	})
	if err != nil {
		t.Fatal(err)
	}
	page := func(query string, count int) core.VideoPage {
		t.Helper()
		var out core.VideoPage
		requestJSON(t, h, "GET", "/api/videos?"+query, nil, 200, &out)
		if out.Total != count || out.Warning != "" {
			t.Fatalf("%s 总数 %d，期望 %d；%s", query, out.Total, count, out.Warning)
		}
		return out
	}
	for _, query := range []string{"source=site&sort=name-asc", "source=qb&sort=name-asc&q=linked", "q=clip&sort=name-asc"} {
		result := page(query, 2)
		if len(result.Items) != 2 || result.Items[0].Name != "clip 2.mp4" || result.Items[1].Name != "clip 10.mp4" {
			t.Fatalf("多集排序错误：%+v", result)
		}
		for _, v := range result.Items {
			if v.LibraryName != "Catalog" || v.Source != "site" || v.QBHash != linked.hash || v.TorrentID != "1" {
				t.Fatalf("未保留文件归属：%+v", v)
			}
			cover := getCatalogCover(t, h, v.CoverURL)
			if cover.Code != 200 || !bytes.Equal(cover.Body.Bytes(), poster) {
				t.Fatal("同任务图片应优先于视频截图")
			}
			frame := getCatalogCover(t, h, v.ThumbnailURL)
			want := image.Rect(0, 0, 960, 540)
			if v.Name == "clip 10.mp4" {
				want = image.Rect(0, 0, 540, 960)
			}
			img, err := jpeg.Decode(bytes.NewReader(frame.Body.Bytes()))
			if err != nil || frame.Code != 200 {
				t.Fatalf("多视频任务应另有可解码的文件截图：%s %v", v.ThumbnailURL, err)
			}
			if img.Bounds() != want {
				t.Fatalf("%s 截图尺寸 %v，期望 %v", v.Name, img.Bounds(), want)
			}
		}
	}
	siteCover := getCatalogCover(t, h, "/api/torrents/test-site/1/cover")
	if siteCover.Code != 200 || !bytes.Equal(siteCover.Body.Bytes(), poster) {
		t.Fatal("未设置站点图时应返回图片")
	}
	qbOnly := page("source=qb_only", 1).Items[0]
	if qbOnly.ThumbnailURL != "" {
		t.Fatal("单视频任务不应另行请求截图")
	}
	if getCatalogCover(t, h, qbOnly.CoverURL+"&image_only=true").Code != 404 {
		t.Fatal("无有效图片时纯图片请求不得回退到截图")
	}
	if qbOnly.QBHash != only.hash || qbOnly.QBFile != only.name+"/movie.mp4" || qbOnly.LibraryID != "" {
		t.Fatal("库外的 qB 视频未正确合并")
	}
	cover := getCatalogCover(t, h, qbOnly.CoverURL)
	if img, err := jpeg.Decode(bytes.NewReader(cover.Body.Bytes())); err != nil || cover.Code != 200 || cover.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("无可用图片时未回退到真实视频截图：%d %v", cover.Code, err)
	} else if img.Bounds() != image.Rect(0, 0, 320, 180) {
		t.Fatalf("低分辨率视频不应被放大：%v", img.Bounds())
	}
	file := page("source=local", 1).Items[0]
	if file.QBHash != "" || !strings.HasPrefix(file.CoverURL, "/api/playback/file/thumbnail?") {
		t.Fatal("独立文件应使用本机缩略图")
	}
	var play core.PlaybackContext
	requestJSON(t, h, "GET", "/api/playback/file?path="+url.QueryEscape(file.Path), nil, 200, &play)
	if play.Source != core.PlaybackSourceFile {
		t.Fatal("同名视频不应误关联到其他目录的任务")
	}
	target := page("source=site&sort=name-asc&limit=1&offset=1", 2).Items[0]
	other := page("source=site&q=clip+2", 1).Items[0]
	if target.ThumbnailURL == "" || other.ThumbnailURL == "" || target.ThumbnailURL == other.ThumbnailURL {
		t.Fatal("分页或搜索后仍应返回各文件独立的截图")
	}
	requestJSON(t, h, "GET", "/api/playback/qb/"+target.QBHash+"?file="+url.QueryEscape(target.QBFile), nil, 200, &play)
	if play.Source != core.PlaybackSourceTorrent || play.CurrentPath != target.Path {
		t.Fatal("点击剧集中的文件应打开精确路径")
	}
	first := page("sort=name-asc&limit=2", 4)
	second := page("sort=name-asc&limit=2&offset=2", 4)
	seen := map[string]bool{}
	for _, v := range append(first.Items, second.Items...) {
		seen[v.Path] = true
	}
	if len(seen) != 4 {
		t.Fatal("分页后出现重复或遗漏")
	}
	linked.removeKeepingFiles(t, client)
	page("source=local", 3)
	page("source=site", 0)
}
