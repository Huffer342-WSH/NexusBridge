package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gopkg.in/yaml.v3"

	"nexusbridge/internal/mihomo"
	"nexusbridge/internal/storage"
)

func mihomoTestApp(t *testing.T) *App {
	t.Helper()
	return openMihomoTestApp(t, filepath.Join(t.TempDir(), "test.db"))
}

func openMihomoTestApp(t *testing.T, path string) *App {
	t.Helper()
	db, err := storage.OpenSQLite(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	t.Setenv("PATH", t.TempDir())
	t.Setenv("NEXUSBRIDGE_MIHOMO_BINARY", "")
	return &App{store: db}
}

func mustMihomoFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustMihomoApply(t *testing.T, a *App, id string, plan MihomoPlan) MihomoInstance {
	t.Helper()
	p, err := a.PreviewMihomo(t.Context(), id, plan)
	if err != nil || p.Token == "" {
		t.Fatal(plan.Action, p.Issues, err)
	}
	v, err := a.ConfirmMihomo(t.Context(), id, p.Action, p.Token)
	if err != nil {
		t.Fatal(plan.Action, err)
	}
	return v
}

func TestMihomoMigrationAndOwnership(t *testing.T) {
	ctx := t.Context()
	a := mihomoTestApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	old := []byte("# original\r\nsecret: controller-private\r\nproxy-providers:\r\n  A: {type: http, url: https://private.invalid/sub}\r\n")
	if err := os.WriteFile(path, old, 0644); err != nil {
		t.Fatal(err)
	}
	if err := a.store.SaveSetting(ctx, storage.MihomoSettingKey, map[string]string{"config_dir": dir}); err != nil {
		t.Fatal(err)
	}
	list, err := a.ListMihomoInstances(ctx)
	if err != nil || len(list) != 1 || list[0].Managed {
		t.Fatal(list, err)
	}
	id := list[0].ID
	req := mihomo.AddProviderRequest{ConfigDir: dir, Name: "B", Kind: "quota", URL: "https://private.invalid/new", ApplyTemplate: true}
	if _, err = a.AddMihomoProvider(ctx, req); err == nil {
		t.Fatal("旧接口绕过接管")
	}
	plan := MihomoPlan{Action: "takeover"}
	blocked, err := a.PreviewMihomo(ctx, id, plan)
	if err != nil || blocked.Token != "" || len(blocked.Issues) != 1 {
		t.Fatal(blocked, err)
	}
	plan.Kinds = map[string]string{"A": "monthly"}
	p, err := a.PreviewMihomo(ctx, id, plan)
	if err != nil || p.Token == "" || p.FileSHA256 != mihomo.Digest(old) {
		t.Fatal(p, err)
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 1 || !bytes.Equal(mustMihomoFile(t, path), old) {
		t.Fatal("预览写入了文件")
	}
	data, _ := json.Marshal(p)
	if bytes.Contains(data, []byte("private")) {
		t.Fatal("预览泄密")
	}
	a.CancelMihomoPreview(id, p.Token)
	if _, e := a.ConfirmMihomo(ctx, id, p.Action, p.Token); e == nil || !bytes.Equal(mustMihomoFile(t, path), old) {
		t.Fatal("取消未作废预览")
	}
	p, err = a.PreviewMihomo(ctx, id, plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.ConfirmMihomo(ctx, id, "initialize", p.Token); err == nil {
		t.Fatal("令牌未绑定动作")
	}
	p, err = a.PreviewMihomo(ctx, id, plan)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, append(old, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = a.ConfirmMihomo(ctx, id, p.Action, p.Token); err == nil {
		t.Fatal("过期令牌覆盖了外部修改")
	}
	if err = os.WriteFile(path, old, 0644); err != nil {
		t.Fatal(err)
	}
	second, err := a.SaveMihomoInstance(ctx, "", MihomoConnection{Name: "other", ConfigPath: dir + string(filepath.Separator) + "." + string(filepath.Separator) + "config.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := a.PreviewMihomo(ctx, second.ID, plan)
	if err != nil {
		t.Fatal(err)
	}
	managed := mustMihomoApply(t, a, id, plan)
	if !managed.Managed || managed.State != "pending_reload" || !bytes.Equal(mustMihomoFile(t, managed.OriginalPath), old) {
		t.Fatal(managed)
	}
	if _, err = a.ConfirmMihomo(ctx, second.ID, other.Action, other.Token); err == nil {
		t.Fatal("重复接管同一文件")
	}
	if _, err = a.AddMihomoProvider(ctx, req); err != nil {
		t.Fatal(err)
	}
	current := mustMihomoFile(t, path)
	if err = a.UpdateMihomoProviderURL(ctx, id, "按月・A", " "); err != nil || !bytes.Equal(current, mustMihomoFile(t, path)) {
		t.Fatal("空值未保留", err)
	}
	if err = a.UpdateMihomoProviderURL(ctx, id, "按月・A", "https://private.invalid/changed"); err != nil {
		t.Fatal(err)
	}
	mustMihomoApply(t, a, id, MihomoPlan{Action: "rollback"})
	if !bytes.Equal(current, mustMihomoFile(t, path)) {
		t.Fatal("未恢复最近有效版本")
	}
	mustMihomoApply(t, a, id, MihomoPlan{Action: "delete", Name: "定量・B"})
	del, err := a.PreviewMihomo(ctx, id, MihomoPlan{Action: "delete", Name: "按月・A"})
	if err != nil || !del.LastProvider || len(del.AffectedGroups) == 0 {
		t.Fatal(del, err)
	}
	if _, err = a.ConfirmMihomo(ctx, id, "delete", del.Token); err != nil {
		t.Fatal(err)
	}
	if _, err = a.ConfirmMihomo(ctx, id, "delete", del.Token); err == nil {
		t.Fatal("令牌被重复消费")
	}
	backups, err := filepath.Glob(filepath.Join(dir, ".nexusbridge-*.bak"))
	if err != nil || len(backups) != 2 {
		t.Fatal("未保留原始和最近版本两份备份", len(backups), err)
	}
	restored := mustMihomoApply(t, a, id, MihomoPlan{Action: "restore"})
	if restored.Managed || !bytes.Equal(mustMihomoFile(t, path), old) {
		t.Fatal("未逐字节恢复原始文件")
	}
	if err = a.DeleteMihomoInstance(ctx, id); err != nil || !bytes.Equal(mustMihomoFile(t, path), old) {
		t.Fatal("移除实例影响文件", err)
	}
}

const testCustomTemplate = `proxy-providers:
  a: {type: http, url: https://samples.invalid/a, override: {additional-prefix: "[按月・a] "}}
  b: {type: http, url: https://samples.invalid/b, override: {additional-prefix: "[定量・b] "}}
x-select: &select {type: select, include-all-providers: true}
x-auto: &auto {type: url-test, include-all-providers: true}
proxy-groups:
  - {name: Group, <<: *select}
rule-providers: {r: {type: http, url: https://rules.invalid/list}}
rules: [ "MATCH,Group" ]
dns: {enable: true}
secret: should-never-be-copied
`

func TestMihomoSnapshotsAndExternalChange(t *testing.T) {
	ctx := t.Context()
	a := mihomoTestApp(t)
	var first MihomoInstance
	for i := range 2 {
		path := filepath.Join(t.TempDir(), "custom.yml")
		v, err := a.SaveMihomoInstance(ctx, "", MihomoConnection{Name: "custom", ConfigPath: path})
		if err != nil {
			t.Fatal(err)
		}
		v = mustMihomoApply(t, a, v.ID, MihomoPlan{Action: "initialize", Source: "custom", Custom: testCustomTemplate})
		if i == 0 {
			first = v
		} else if first.TemplateSHA256 != v.TemplateSHA256 {
			t.Fatal("相同模板未复用摘要")
		}
	}
	if err := a.AddInstanceMihomoProvider(ctx, first.ID, "one", "monthly", "https://sub.invalid/one"); err != nil {
		t.Fatal(err)
	}
	var raw json.RawMessage
	if ok, err := a.store.LoadSetting(ctx, storage.MihomoSettingKey, &raw); err != nil || !ok {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("invalid")) || bytes.Contains(raw, []byte("MATCH,Group")) {
		t.Fatal("元数据包含订阅或完整快照")
	}
	snap, err := a.snapshot(ctx, first.TemplateSHA256)
	if err != nil || !bytes.Contains(snap, []byte("MATCH,Group")) || bytes.Contains(snap, []byte("samples.invalid")) {
		t.Fatal(err)
	}
	updated := mustMihomoApply(t, a, first.ID, MihomoPlan{Action: "template", Source: "custom", Custom: strings.Replace(testCustomTemplate, "enable: true", "enable: false", 1)})
	b := mustMihomoFile(t, first.ConfigPath)
	if updated.TemplateSHA256 == first.TemplateSHA256 || !bytes.Contains(b, []byte("https://sub.invalid/one")) || bytes.Contains(b, []byte("should-never")) {
		t.Fatal("升级没有保留订阅或覆盖了部署字段")
	}
	if err = os.WriteFile(first.ConfigPath, append(b, []byte("\nsecret: external-private\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	list, err := a.ListMihomoInstances(ctx)
	if err != nil || list[0].State != "external_change" || !slices.Contains(list[0].ExternalChanges, "secret") {
		t.Fatal(list, err)
	}
	if err = a.AddInstanceMihomoProvider(ctx, first.ID, "two", "quota", "https://sub.invalid/two"); err == nil {
		t.Fatal("覆盖了外部修改")
	}
	if _, err = a.PreviewMihomo(ctx, first.ID, MihomoPlan{Action: "rollback"}); err == nil {
		t.Fatal("外部改动后允许回滚")
	}
	mustMihomoApply(t, a, first.ID, MihomoPlan{Action: "exit"})
	if !bytes.Contains(mustMihomoFile(t, first.ConfigPath), []byte("external-private")) {
		t.Fatal("退出管理改变文件")
	}
}

// TestMihomoTemplateUpgradeOffline 验证发布版仅在预览时获取，重开数据库后仍可离线按原模板维护订阅。
func TestMihomoTemplateUpgradeOffline(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "settings.db")
	a := openMihomoTestApp(t, dbPath)
	create := func(name string) MihomoInstance {
		t.Helper()
		v, err := a.SaveMihomoInstance(ctx, "", MihomoConnection{Name: name, ConfigPath: filepath.Join(dir, name+".yaml")})
		if err != nil {
			t.Fatal(err)
		}
		return mustMihomoApply(t, a, v.ID, MihomoPlan{Action: "initialize"})
	}
	first, second := create("primary"), create("secondary")
	otherFile := mustMihomoFile(t, second.ConfigPath)
	const monthly = "https://sub.invalid/monthly?token=one"
	const quota = "https://sub.invalid/quota?token=two"
	if err := a.AddInstanceMihomoProvider(ctx, first.ID, "A", "monthly", monthly); err != nil {
		t.Fatal(err)
	}
	if err := a.AddInstanceMihomoProvider(ctx, first.ID, "B", "quota", quota); err != nil {
		t.Fatal(err)
	}
	// 独立解析成品，核对地址归属、模板规则与订阅样式，避免仅凭摘要判断升级成功。
	check := func(group string, want map[string]string) {
		t.Helper()
		var cfg struct {
			Rules     []string `yaml:"rules"`
			Providers map[string]struct {
				URL      string `yaml:"url"`
				Interval int    `yaml:"interval"`
			} `yaml:"proxy-providers"`
		}
		if err := yaml.Unmarshal(mustMihomoFile(t, first.ConfigPath), &cfg); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(cfg.Rules, []string{"MATCH," + group}) || len(cfg.Providers) != len(want) {
			t.Fatal("模板规则或订阅数量不符", cfg.Rules, len(cfg.Providers))
		}
		for name, address := range want {
			p := cfg.Providers[name]
			if p.URL != address || (group == "Release" && p.Interval != 7200) {
				t.Fatal("订阅地址或模板选项不符", name)
			}
		}
	}
	both := map[string]string{"按月・A": monthly, "定量・B": quota}
	custom := mustMihomoApply(t, a, first.ID, MihomoPlan{Action: "template", Source: "custom", Custom: testCustomTemplate})
	if custom.TemplateSHA256 == first.TemplateSHA256 {
		t.Fatal("自定义模板未生效")
	}
	check("Group", both)
	before := mustMihomoFile(t, first.ConfigPath)
	for _, invalid := range []string{"broken: [", strings.Replace(testCustomTemplate, "MATCH,Group", "MATCH,Missing", 1), strings.Replace(testCustomTemplate, "type: http", "type: file", 1)} {
		p, err := a.PreviewMihomo(ctx, first.ID, MihomoPlan{Action: "template", Source: "custom", Custom: invalid})
		if err == nil || p.Token != "" || !bytes.Equal(before, mustMihomoFile(t, first.ConfigPath)) {
			t.Fatal("无效模板未在预览阶段拒绝", err)
		}
	}
	release := strings.ReplaceAll(testCustomTemplate, "Group", "Release")
	release = strings.ReplaceAll(release, "type: http, url: https://samples", "type: http, interval: 7200, url: https://samples")
	var requests atomic.Int32
	publisher := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "GET" || r.Host != "raw.githubusercontent.com" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" {
			t.Error("发布请求目标或凭据错误")
		}
		fmt.Fprint(w, release)
	}))
	defer publisher.Close()
	transport := publisher.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig.ServerName = "127.0.0.1"
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, publisher.Listener.Addr().String())
	}
	a.httpTransport.Replace(transport)
	plan := MihomoPlan{Action: "template", Source: "github"}
	p, err := a.PreviewMihomo(ctx, first.ID, plan)
	if err != nil || p.Token == "" || p.TemplateSHA256 == custom.TemplateSHA256 || requests.Load() != 1 || !bytes.Equal(before, mustMihomoFile(t, first.ConfigPath)) {
		t.Fatal("发布版预览错误或提前写入", err)
	}
	// 预览成功后立即断网，确认必须严格使用已预览的版本。
	var attempts atomic.Int32
	offline := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		attempts.Add(1)
		return nil, errors.New("offline")
	}}
	a.httpTransport.Replace(offline)
	updated, err := a.ConfirmMihomo(ctx, first.ID, p.Action, p.Token)
	if err != nil || updated.TemplateSHA256 != p.TemplateSHA256 || attempts.Load() != 0 {
		t.Fatal("确认时重新下载或使用了错误模板", err)
	}
	check("Release", both)
	if err = a.store.Close(); err != nil {
		t.Fatal(err)
	}
	a = openMihomoTestApp(t, dbPath)
	a.httpTransport.Replace(offline)
	d, err := a.GetMihomoInstance(ctx, first.ID)
	if err != nil || !d.Instance.Managed || d.Instance.State != "pending_reload" || d.Instance.TemplateSHA256 != updated.TemplateSHA256 || d.Instance.FileSHA256 != updated.FileSHA256 || len(d.Providers) != 2 {
		t.Fatal("重开存储后管理状态或模板丢失", err, d)
	}
	if _, err = a.PreviewMihomo(ctx, first.ID, plan); err == nil || attempts.Load() != 1 {
		t.Fatal("断网时应拒绝显式发布版升级", err)
	}
	if err = a.AddInstanceMihomoProvider(ctx, first.ID, "C", "quota", "https://sub.invalid/c"); err != nil {
		t.Fatal(err)
	}
	both["定量・C"] = "https://sub.invalid/c"
	check("Release", both)
	both["按月・A"] = "https://sub.invalid/new"
	if err = a.UpdateMihomoProviderURL(ctx, first.ID, "按月・A", both["按月・A"]); err != nil {
		t.Fatal(err)
	}
	check("Release", both)
	final := mustMihomoApply(t, a, first.ID, MihomoPlan{Action: "delete", Name: "定量・B"})
	delete(both, "定量・B")
	check("Release", both)
	if attempts.Load() != 1 || final.TemplateSHA256 != updated.TemplateSHA256 {
		t.Fatal("日常写入访问了网络或更换了快照")
	}
	other, err := a.GetMihomoInstance(ctx, second.ID)
	if err != nil || !other.Instance.Managed || other.Instance.TemplateSHA256 != second.TemplateSHA256 || len(other.Providers) != 0 || !bytes.Equal(otherFile, mustMihomoFile(t, second.ConfigPath)) {
		t.Fatal("另一个实例的模板或文件受到影响", err)
	}
}

func TestMihomoCredentialBinding(t *testing.T) {
	a := mihomoTestApp(t)
	var leaked atomic.Bool
	server := func(trusted bool) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !trusted && r.Header.Get("Authorization") != "" {
				leaked.Store(true)
			}
			if r.Header.Get("Authorization") != "Bearer confidential" {
				w.WriteHeader(401)
				return
			}
			if r.URL.Path == "/version" {
				fmt.Fprint(w, `{"version":"v1"}`)
			} else {
				fmt.Fprint(w, `{"port":7890}`)
			}
		}))
	}
	first, other := server(true), server(false)
	defer first.Close()
	defer other.Close()
	ctx := t.Context()
	v, err := a.SaveMihomoInstance(ctx, "", MihomoConnection{Name: "remote", Controller: first.URL, Panel: "https://panel.invalid/ui/"})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.AuthorizeMihomo(ctx, v.ID, first.URL, "confidential"); err != nil {
		t.Fatal(err)
	}
	list, _ := a.ListMihomoInstances(ctx)
	b, _ := json.Marshal(list)
	if !list[0].HasSecret || list[0].Managed || bytes.Contains(b, []byte("confidential")) {
		t.Fatal("凭据隔离失败")
	}
	if p, e := a.ProbeMihomo(ctx, v.ID, ""); e != nil || p.Status != "connected" {
		t.Fatal(p, e)
	}
	if p, e := a.ProbeMihomo(ctx, v.ID, other.URL); e != nil || p.Status != "auth_required" || leaked.Load() {
		t.Fatal(p, e)
	}
	if _, err = a.RefreshMihomoProvider(ctx, v.ID, "a"); err == nil {
		t.Fatal("纯远端执行写操作")
	}
	if _, err = a.PreviewMihomo(ctx, v.ID, MihomoPlan{Action: "initialize"}); err == nil {
		t.Fatal("纯远端初始化成功")
	}
	cfg := v.MihomoConnection
	cfg.Controller = other.URL
	v, err = a.SaveMihomoInstance(ctx, v.ID, cfg)
	if err != nil || v.HasSecret {
		t.Fatal("地址变化未清空密钥", err)
	}
	if err = a.AuthorizeMihomo(ctx, v.ID, first.URL, "confidential"); err == nil || leaked.Load() {
		t.Fatal("旧目标授权成功")
	}
}

func TestMihomoReloadRecovery(t *testing.T) {
	a := mihomoTestApp(t)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "custom.yaml")
	var mode atomic.Int32
	var loads atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mode.Load() == 1 || r.URL.Path == "/empty" {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	}))
	defer source.Close()
	var cancel context.CancelFunc
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/configs":
			var body map[string]string
			if r.Method != "PUT" || r.URL.RequestURI() != "/configs?force=true" ||
				json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 || body["path"] != "/remote/mihomo.yaml" {
				t.Error("未按对端路径重载")
			}
			loads.Add(1)
			switch mode.Load() {
			case 2:
				mode.Store(0)
				w.WriteHeader(400)
				return
			case 3:
				if err := os.WriteFile(path, []byte("port: 1999\n"), 0600); err != nil {
					t.Error(err)
				}
				w.WriteHeader(400)
				return
			case 4:
				cancel()
				<-r.Context().Done()
				return
			case 5:
				data, err := os.ReadFile(path)
				if err != nil || !bytes.Contains(data, []byte("MATCH,Updated")) {
					t.Error("重载时共享目录中没有待验证的新模板", err)
				}
				mode.Store(0)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(204)
		case "/providers/proxies":
			b, err := os.ReadFile(path)
			if err != nil {
				t.Error(err)
			}
			if !bytes.Contains(b, []byte("按月・A")) {
				fmt.Fprint(w, `{"providers":{}}`)
				return
			}
			address := source.URL
			if bytes.Contains(b, []byte(source.URL+"/empty")) {
				address += "/empty"
			}
			resp, err := http.Get(address)
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
			nodes := "[{}]"
			if resp.StatusCode == 503 {
				nodes = "[]"
			}
			fmt.Fprintf(w, `{"providers":{"按月・A":{"vehicleType":"HTTP","proxies":%s}}}`, nodes)
		case "/proxies":
			fmt.Fprint(w, `{"proxies":{"Group":{}}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer controller.Close()
	v, err := a.SaveMihomoInstance(ctx, "", MihomoConnection{Name: "loopback", ConfigPath: path, Controller: controller.URL, ReloadPath: "/remote/mihomo.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	v = mustMihomoApply(t, a, v.ID, MihomoPlan{Action: "initialize", Source: "custom", Custom: testCustomTemplate})
	if v.State != "running" {
		t.Fatal(v)
	}
	mode.Store(1)
	if err = a.AddInstanceMihomoProvider(ctx, v.ID, "A", "monthly", source.URL); !errors.Is(err, mihomo.ErrNoNodes) {
		t.Fatal("204 + 503 未区分", err)
	}
	list, _ := a.ListMihomoInstances(ctx)
	if list[0].State != "source_error" || list[0].Frozen {
		t.Fatal(list)
	}
	mode.Store(0)
	if err = a.RecoverMihomo(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	working := mustMihomoFile(t, path)
	upgrade, err := a.PreviewMihomo(ctx, v.ID, MihomoPlan{Action: "template", Source: "custom", Custom: strings.ReplaceAll(testCustomTemplate, "Group", "Updated")})
	if err != nil || upgrade.Token == "" || upgrade.TemplateSHA256 == v.TemplateSHA256 {
		t.Fatal("模板升级预览失败", err)
	}
	beforeLoads := loads.Load()
	mode.Store(5)
	if _, err = a.ConfirmMihomo(ctx, v.ID, upgrade.Action, upgrade.Token); !errors.Is(err, mihomo.ErrReload) || loads.Load() != beforeLoads+2 {
		t.Fatal("拒绝模板升级后未重新加载原配置", err)
	}
	list, err = a.ListMihomoInstances(ctx)
	if err != nil || len(list) != 1 || list[0].Frozen || list[0].State != "running" || !list[0].Managed ||
		list[0].TemplateSHA256 != v.TemplateSHA256 || list[0].FileSHA256 != mihomo.Digest(working) || !bytes.Equal(mustMihomoFile(t, path), working) {
		t.Fatal("模板升级失败后未恢复旧文件、摘要和管理状态", err, list)
	}
	err = a.UpdateMihomoProviderURL(ctx, v.ID, "按月・A", source.URL+"/empty")
	if !errors.Is(err, mihomo.ErrNoNodes) || !bytes.Equal(mustMihomoFile(t, path), working) {
		t.Fatal("改址后零节点没有撤销", err)
	}
	count := loads.Load()
	mode.Store(2)
	err = a.UpdateMihomoProviderURL(ctx, v.ID, "按月・A", source.URL+"/rejected")
	if !errors.Is(err, mihomo.ErrReload) || loads.Load() != count+2 || !bytes.Equal(mustMihomoFile(t, path), working) {
		t.Fatal("未回滚并重载旧版", err)
	}
	var interrupted context.Context
	interrupted, cancel = context.WithCancel(ctx)
	defer cancel()
	mode.Store(4)
	err = a.UpdateMihomoProviderURL(interrupted, v.ID, "按月・A", source.URL+"/timeout")
	list, _ = a.ListMihomoInstances(ctx)
	if !errors.Is(err, mihomo.ErrTimeout) || !list[0].Frozen {
		t.Fatal("未知状态未冻结", err, list)
	}
	if err = a.UpdateMihomoProviderURL(ctx, v.ID, "按月・A", source.URL+"/unsafe"); err == nil {
		t.Fatal("冻结未生效")
	}
	mode.Store(0)
	mustMihomoApply(t, a, v.ID, MihomoPlan{Action: "rollback"})
	if !bytes.Equal(mustMihomoFile(t, path), working) {
		t.Fatal("冻结后回滚未恢复")
	}
	mode.Store(3)
	err = a.UpdateMihomoProviderURL(ctx, v.ID, "按月・A", source.URL+"/race")
	list, _ = a.ListMihomoInstances(ctx)
	if err == nil || !list[0].Frozen || string(mustMihomoFile(t, path)) != "port: 1999\n" {
		t.Fatal("回滚覆盖了外部修改", err, list)
	}
}

func TestMihomoConcurrentConfirmAndTamperedBackup(t *testing.T) {
	a := mihomoTestApp(t)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "custom.yml")
	if err := os.WriteFile(path, []byte("mixed-port: 9898\n"), 0600); err != nil {
		t.Fatal(err)
	}
	instance, err := a.SaveMihomoInstance(ctx, "", MihomoConnection{Name: "concurrent", ConfigPath: path})
	if err != nil {
		t.Fatal(err)
	}
	plan := MihomoPlan{Action: "takeover", Source: "custom", Custom: testCustomTemplate}
	p, err := a.PreviewMihomo(ctx, instance.ID, plan)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { _, e := a.ConfirmMihomo(ctx, instance.ID, p.Action, p.Token); results <- e }()
	}
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatal("并发确认应且仅应成功一次", first, second)
	}
	current := mustMihomoFile(t, path)
	instances, err := a.ListMihomoInstances(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, err = a.PreviewMihomo(ctx, instance.ID, MihomoPlan{Action: "restore"})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(instances[0].OriginalPath, []byte("secret: tampered\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = a.ConfirmMihomo(ctx, instance.ID, p.Action, p.Token); err == nil || !bytes.Equal(current, mustMihomoFile(t, path)) {
		t.Fatal("使用已被替换的备份")
	}
	if err = a.store.SaveSetting(ctx, templateKey+instances[0].TemplateSHA256, "tampered"); err != nil {
		t.Fatal(err)
	}
	if err = a.AddInstanceMihomoProvider(ctx, instance.ID, "A", "quota", "https://sub.invalid"); err == nil || !bytes.Equal(current, mustMihomoFile(t, path)) {
		t.Fatal("未校验持久快照摘要")
	}
}
