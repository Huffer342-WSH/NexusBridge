package tests

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"nexusbridge/internal/core"
	"nexusbridge/internal/fetcher"
	"nexusbridge/internal/parser"
	"nexusbridge/internal/requestpolicy"
	"nexusbridge/internal/server"
)

// TestKamePTListResponse 区分登录、访问验证、异常响应和正常空列表。
func TestKamePTListResponse(t *testing.T) {
	def, err := parser.LoadSiteDefinition(filepath.Join("..", "internal", "builtin", "sites", "kamept.json"))
	if err != nil {
		t.Fatal(err)
	}
	page, err := parser.ParsePageWithDefinition(readFixtureFile(t, "fixtures/torrents_page.html"), def)
	if err != nil || len(page.Torrents) != 2 || page.Torrents[0].ID != 43042 || page.Torrents[0].CoverURL == "" {
		t.Fatalf("KamePT 示例种子缺失：%d %v", len(page.Torrents), err)
	}
	for html, want := range map[string]string{
		`<form><input type="password"></form>`:                    "登录",
		`<form id="challenge-form"></form>`:                       "验证",
		`<html>unexpected</html>`:                                 "未返回",
		`<table class="torrents"><tr><td>empty</td></tr></table>`: "",
	} {
		_, err := parser.ParsePageWithDefinition([]byte(html), def)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("期望错误包含 %q，得到 %v", want, err)
		}
	}
}

// TestMediaPinning 使用站点扫描生成真实的内存置顶快照，核对关闭后的排序、计数和分页。
func TestMediaPinning(t *testing.T) {
	page := readFixtureFile(t, "fixtures/torrents_page.html")
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/torrents.php":
			_, _ = w.Write(page)
		case "/download.php":
			_, _ = w.Write([]byte("d4:infod6:lengthi0e4:name5:clock12:piece lengthi16384e6:pieces0:ee"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer source.Close()
	cfg := fixtureSiteConfig(t, source.URL)
	app, err := core.NewApp(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if _, err := app.SaveSiteCredential(t.Context(), core.SiteCredential{SiteID: "test-site", Cookie: "sid=fixture"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveFetchSettings(t.Context(), core.FetchSettings{MaxPages: 1}); err != nil {
		t.Fatal(err)
	}
	if result, err := app.FetchSite(t.Context(), "test-site"); err != nil || result.Fetched != 2 {
		t.Fatalf("扫描失败：%+v %v", result, err)
	}
	handler := server.New(cfg, app, "").Handler()
	for _, tc := range []struct {
		query  string
		ids    []string
		pinned bool
	}{
		{"include_pinned=false&site_id=test-site", []string{"43043", "43042"}, false},
		{"include_pinned=false&q=Fixture&qb_task=absent", []string{"43043", "43042"}, false},
		{"include_pinned=false&q=One", []string{"43042"}, false},
		{"include_pinned=true&site_id=test-site", []string{"43042", "43043"}, true},
	} {
		for offset := 0; offset <= len(tc.ids); offset++ {
			var result core.TorrentPage
			requestJSON(t, handler, "GET", fmt.Sprintf("/api/torrents?%s&offset=%d&limit=1", tc.query, offset), nil, 200, &result)
			if result.Total != len(tc.ids) || len(result.Items) != min(1, len(tc.ids)-offset) {
				t.Fatalf("查询 %s 页偏移 %d：总数 %d，返回 %d", tc.query, offset, result.Total, len(result.Items))
			}
			if offset < len(tc.ids) && (result.Items[0].ID != tc.ids[offset] || (result.Items[0].StickyLevel > 0) != (tc.pinned && offset == 0)) {
				t.Fatalf("查询 %s 页偏移 %d：期望 %s，实际 %s，置顶等级 %d", tc.query, offset, tc.ids[offset], result.Items[0].ID, result.Items[0].StickyLevel)
			}
		}
	}
}

// TestFetcherReevaluatesCookiesOnRedirect 经回环代理模拟跨域跳转，核对站点、图片域和第三方收到的 Cookie。
func TestFetcherReevaluatesCookiesOnRedirect(t *testing.T) {
	const base = "http://site.invalid"
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case "site.invalid":
			if _, err := r.Cookie("sid"); err != nil {
				t.Error("站点请求缺少登录凭据")
			}
			http.Redirect(w, r, "http://img.site.invalid/file", 302)
		case "img.site.invalid":
			if r.Header.Get("Cookie") != "asset=ok" {
				t.Error("图片域应只收到白名单 Cookie")
			}
			http.Redirect(w, r, "http://img.site.invalid.other.invalid/file", 302)
		case "img.site.invalid.other.invalid":
			if r.Header.Get("Cookie") != "" {
				t.Error("第三方收到私站凭据")
			}
			_, _ = w.Write([]byte("done"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer proxy.Close()
	addr, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{Proxy: http.ProxyURL(addr)}
	defer transport.CloseIdleConnections()
	cookies := []*http.Cookie{{Name: "sid", Value: "demo"}, {Name: "asset", Value: "ok"}}
	rules := []requestpolicy.Rule{{DomainSuffix: "img.site.invalid", CookieNames: []string{"asset"}}}
	result, err := fetcher.FetchTorrentsURL(t.Context(), base, fetcher.FetchOptions{
		Client: &http.Client{Transport: transport},
		CookieResolver: func(target string) ([]*http.Cookie, error) {
			r, err := requestpolicy.ResolveCookies(base, target, rules, cookies)
			return r.Cookies, err
		},
	})
	if err != nil || string(result.Body) != "done" {
		t.Fatalf("跨域请求未完成：%v", err)
	}
}
