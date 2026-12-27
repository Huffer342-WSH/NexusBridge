package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"nexusbridge/internal/config"
	"nexusbridge/internal/core"
)

const instancesPath = "/api/settings/mihomo/instances"

type mihomoAPI struct {
	t       *testing.T
	handler http.Handler
	path    string
}

func newMihomoAPI(t *testing.T) mihomoAPI {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("NEXUSBRIDGE_MIHOMO_CONFIG_DIR", dir)
	t.Setenv("NEXUSBRIDGE_MIHOMO_BINARY", "")
	t.Setenv("PATH", dir)
	cfg := config.Default()
	cfg.SitesDir = t.TempDir()
	cfg.Storage.Path = filepath.Join(t.TempDir(), "test.db")
	app, err := core.NewApp(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close() })
	return mihomoAPI{t, New(cfg, app, "").Handler(), filepath.Join(dir, "config.yaml")}
}

func (a mihomoAPI) call(method, path string, body any, status int) map[string]any {
	a.t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		a.t.Fatal(err)
	}
	w := httptest.NewRecorder()
	a.handler.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader(b)))
	if strings.Contains(w.Body.String(), "private.invalid") || strings.Contains(w.Body.String(), "test-secret") {
		a.t.Fatalf("%s %s 响应泄露敏感内容", method, path)
	}
	if w.Code != status {
		a.t.Fatalf("%s %s 得到 %d，期望 %d：%s", method, path, w.Code, status, w.Body)
	}
	if status == 204 {
		if w.Body.Len() != 0 {
			a.t.Fatal("空响应包含正文")
		}
		return nil
	}
	var v map[string]any
	if err = json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		a.t.Fatal(err)
	}
	return v
}

func (a mihomoAPI) apply(base, action string) map[string]any {
	a.t.Helper()
	plan := map[string]any{"action": action}
	p := a.call("POST", base+"/preview", plan, 200)
	plan["token"] = p["token"]
	return a.call("POST", base+"/confirm", plan, 200)
}

// TestMihomoHTTPManagement 验证只读边界、一次性确认及最终写入的订阅。
func TestMihomoHTTPManagement(t *testing.T) {
	a := newMihomoAPI(t)
	list := a.call("GET", instancesPath, nil, 200)
	if list["default_config_path"] != a.path || len(list["instances"].([]any)) != 0 {
		t.Fatal(list)
	}
	in := map[string]string{"name": "local", "config_path": a.path}
	v := a.call("POST", instancesPath, in, 201)
	base := instancesPath + "/" + v["id"].(string)
	sub := map[string]string{"name": "A", "kind": "monthly", "url": "https://private.invalid/sub"}
	a.call("POST", base+"/providers", sub, 400)
	a.call("POST", "/api/settings/mihomo/providers", sub, 400)
	plan := map[string]any{"action": "initialize", "source": "builtin"}
	p := a.call("POST", base+"/preview", plan, 200)
	confirm := map[string]any{"action": "initialize", "token": p["token"]}
	a.call("POST", base+"/cancel", map[string]any{"token": p["token"]}, 204)
	a.call("POST", base+"/confirm", confirm, 400)
	if _, err := os.Stat(a.path); !os.IsNotExist(err) {
		t.Fatal("预览或取消写入了文件")
	}
	if got := a.apply(base, "initialize"); got["state"] != "pending_reload" || got["managed"] != true {
		t.Fatal(got)
	}
	a.call("DELETE", base, nil, 400)
	a.call("POST", base+"/providers", sub, 204)
	a.call("POST", base+"/providers", sub, 400)
	edit := map[string]string{"name": "按月・A", "url": "https://private.invalid/new"}
	a.call("PUT", base+"/providers", edit, 204)
	edit["url"] = ""
	a.call("PUT", base+"/providers", edit, 204)
	data, err := os.ReadFile(a.path)
	if err != nil || !bytes.Contains(data, []byte("https://private.invalid/new")) {
		t.Fatal("改址后未保留新地址", err)
	}
	a.call("GET", "/api/settings/mihomo", nil, 200)
	a.apply(base, "template")
	p = a.call("POST", base+"/preview", map[string]string{"action": "delete", "name": "按月・A"}, 200)
	if p["last_provider"] != true || len(p["affected_groups"].([]any)) == 0 {
		t.Fatal(p)
	}
	confirm = map[string]any{"action": "delete", "token": p["token"]}
	a.call("POST", base+"/confirm", confirm, 200)
	a.call("POST", base+"/confirm", confirm, 400)
	if len(a.call("GET", base, nil, 200)["providers"].([]any)) != 0 {
		t.Fatal("删除未生效")
	}
	a.apply(base, "rollback")
	if len(a.call("GET", base, nil, 200)["providers"].([]any)) != 1 {
		t.Fatal("回滚未恢复订阅")
	}
	a.apply(base, "exit")
	a.call("DELETE", base, nil, 204)
	if _, err = os.Stat(a.path); err != nil {
		t.Fatal("删除连接不应删除文件", err)
	}
}

// TestMihomoHTTPMigration 验证旧目录只读迁移、补选决定及外部改动保护。
func TestMihomoHTTPMigration(t *testing.T) {
	a := newMihomoAPI(t)
	old := []byte("secret: test-secret\nproxies: [{name: old}]\nproxy-providers:\n  A: {type: http, url: https://private.invalid/sub, header: {X-Test: [test-secret]}}\n  B: {type: file, path: b.yaml}\n")
	if err := os.WriteFile(a.path, old, 0600); err != nil {
		t.Fatal(err)
	}
	a.call("POST", "/api/settings/mihomo/directory", map[string]string{"config_dir": filepath.Dir(a.path)}, 200)
	list := a.call("GET", instancesPath, nil, 200)
	base := instancesPath + "/" + list["instances"].([]any)[0].(map[string]any)["id"].(string)
	plan := map[string]any{"action": "takeover"}
	p := a.call("POST", base+"/preview", plan, 200)
	if p["token"] != nil || len(p["issues"].([]any)) < 4 {
		t.Fatal(p)
	}
	plan["keep_static"], plan["kinds"], plan["reset"], plan["discard"] = true, map[string]string{"A": "quota"}, []string{"A"}, []string{"B"}
	p = a.call("POST", base+"/preview", plan, 200)
	a.call("POST", base+"/confirm", map[string]any{"action": "takeover", "token": p["token"]}, 200)
	a.apply(base, "restore")
	if data, err := os.ReadFile(a.path); err != nil || !bytes.Equal(old, data) {
		t.Fatal("未恢复原文件")
	}
	p = a.call("POST", base+"/preview", plan, 200)
	if err := os.WriteFile(a.path, append(old, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	a.call("POST", base+"/confirm", map[string]any{"action": "takeover", "token": p["token"]}, 400)
}

// TestMihomoHTTPController 验证密钥仅发送至确认地址，离线时仍能读取本地订阅。
func TestMihomoHTTPController(t *testing.T) {
	a := newMihomoAPI(t)
	var refreshed atomic.Bool
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-secret" {
			http.Error(w, "test-secret", 401)
			return
		}
		switch r.URL.Path {
		case "/version":
			fmt.Fprint(w, `{"version":"v1"}`)
		case "/configs":
			fmt.Fprint(w, `{"mode":"rule"}`)
		case "/providers/proxies":
			fmt.Fprint(w, `{"providers":{"按月・A":{"vehicleType":"HTTP","proxies":[{}],"updatedAt":"2026-01-01T00:00:00Z"},"auto":{"vehicleType":"Compatible"}}}`)
		case "/providers/proxies/按月・A":
			refreshed.Store(r.Method == "PUT")
			w.WriteHeader(204)
		default:
			http.NotFound(w, r)
		}
	}))
	defer controller.Close()
	in := map[string]string{"name": "remote", "controller": controller.URL, "panel": "https://panel.invalid/ui/"}
	v := a.call("POST", instancesPath, in, 201)
	base := instancesPath + "/" + v["id"].(string)
	probe := map[string]string{"instance_id": v["id"].(string)}
	if a.call("POST", instancesPath+"/probe", probe, 200)["status"] != "auth_required" {
		t.Fatal("未识别待授权状态")
	}
	secret := map[string]string{"address": "http://127.0.0.1:7890", "secret": "test-secret"}
	a.call("POST", base+"/authorize", secret, 400)
	a.call("POST", base+"/authorize", map[string]string{"address": controller.URL, "secret": "wrong-test-secret"}, 400)
	unauthorized := a.call("GET", base, nil, 200)
	if unauthorized["controller"].(map[string]any)["status"] != "auth_required" || unauthorized["instance"].(map[string]any)["has_secret"] != false {
		t.Fatal("401 后错误保存密钥或标记为已连接", unauthorized)
	}
	secret["address"] = controller.URL
	a.call("POST", base+"/authorize", secret, 204)
	d := a.call("GET", base, nil, 200)
	if len(d["providers"].([]any)) != 1 || d["controller"].(map[string]any)["version"] != "v1" {
		t.Fatal(d)
	}
	remote := d["instance"].(map[string]any)
	live := d["providers"].([]any)[0].(map[string]any)
	if remote["managed"] != false || remote["config_path"] != "" || remote["panel"] != in["panel"] ||
		!strings.Contains(remote["hint"].(string), "挂载") || live["name"] != "按月・A" || live["live"] != true || live["nodes"] != float64(1) {
		t.Fatal("纯控制器连接缺少挂载提示、独立面板或运行统计", d)
	}
	for _, action := range []string{"initialize", "takeover", "template", "delete", "restore", "rollback"} {
		a.call("POST", base+"/preview", map[string]string{"action": action, "name": "按月・A"}, 400)
	}
	a.call("POST", base+"/providers", map[string]string{"name": "B", "kind": "quota", "url": "https://private.invalid/b"}, 400)
	a.call("PUT", base+"/providers", map[string]string{"name": "按月・A", "url": "https://private.invalid/new"}, 400)
	a.call("POST", base+"/providers/refresh", map[string]string{"name": "按月・A"}, 400)
	a.call("POST", base+"/recover", nil, 400)
	if _, err := os.Stat(a.path); !os.IsNotExist(err) || refreshed.Load() {
		t.Fatal("只读操作写入默认文件或触发控制器刷新", err)
	}
	in["controller"], in["config_path"] = " ", a.path
	a.call("PUT", base, in, 400)
	in["controller"] = ""
	if a.call("PUT", base, in, 200)["has_secret"] != false {
		t.Fatal("切换目标后保留了授权")
	}
	a.apply(base, "initialize")
	a.call("POST", base+"/providers", map[string]string{"name": "A", "kind": "monthly", "url": "https://private.invalid/a"}, 204)
	in["controller"], in["reload_path"] = controller.URL, "/peer/config.yaml"
	a.call("PUT", base, in, 200)
	a.call("POST", base+"/authorize", secret, 204)
	a.call("POST", base+"/providers/refresh", map[string]string{"name": "按月・A"}, 200)
	d = a.call("GET", base, nil, 200)
	p := d["providers"].([]any)[0].(map[string]any)
	if !refreshed.Load() || p["nodes"] != float64(1) || p["live"] != true || p["updated_at"] == nil {
		t.Fatal(d)
	}
	controller.Close()
	d = a.call("GET", base, nil, 200)
	p = d["providers"].([]any)[0].(map[string]any)
	if d["controller_error"] == nil || p["name"] != "按月・A" || p["live"] != false || d["instance"].(map[string]any)["managed"] != true {
		t.Fatal(d)
	}
	a.call("POST", base+"/recover", nil, 400)
}
