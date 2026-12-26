// 本机测试共用的临时目录、合成站点和请求辅助函数。
package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nexusbridge/internal/config"
)

// TestMain 让直接执行 go test 时的临时数据库和测试文件也留在项目内。
func TestMain(m *testing.M) {
	root, err := filepath.Abs("output")
	if err != nil {
		panic(err)
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		panic(err)
	}
	actual, err := filepath.EvalSymlinks(root)
	if err != nil || !strings.EqualFold(filepath.Clean(actual), root) {
		panic("测试输出目录不能重定向到其他位置")
	}
	if env := os.Getenv("NB_TEST_ROOT"); env != "" {
		if filepath.Dir(env) != root || !strings.HasPrefix(filepath.Base(env), "run-") {
			panic("无效的测试目录")
		}
		root = env
	}
	for _, name := range []string{"TEMP", "TMP", "TMPDIR"} {
		if err = os.Setenv(name, root); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}

func requestJSON(t *testing.T, handler http.Handler, method, path string, input any, wantStatus int, output any) {
	t.Helper()
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			t.Fatalf("marshal %s %s request: %v", method, path, err)
		}
		body = bytes.NewReader(data)
	}
	request := httptest.NewRequest(method, path, body)
	if input != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != wantStatus {
		t.Fatalf("%s %s status: want %d, got %d: %s", method, path, wantStatus, response.Code, response.Body.String())
	}
	if output != nil {
		if err := json.Unmarshal(response.Body.Bytes(), output); err != nil {
			t.Fatalf("decode %s %s response: %v; body=%s", method, path, err, response.Body.String())
		}
	}
}

func readFixtureFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func fixtureSiteConfig(t *testing.T, siteURL string) config.Config {
	t.Helper()
	tempDir := t.TempDir()
	sitesDir := filepath.Join(tempDir, "sites")
	if err := os.MkdirAll(sitesDir, 0o755); err != nil {
		t.Fatalf("create sites dir: %v", err)
	}
	definition := bytes.ReplaceAll(readFixtureFile(t, "fixtures/site_parse_config.json"), []byte("https://example.invalid"), []byte(siteURL))
	if err := os.WriteFile(filepath.Join(sitesDir, "test-site.json"), definition, 0o600); err != nil {
		t.Fatalf("write site definition: %v", err)
	}
	cfg := config.Default()
	cfg.Storage.Path = filepath.Join(tempDir, "fixture.db")
	cfg.SitesDir = sitesDir
	return cfg
}
