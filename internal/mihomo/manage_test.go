package mihomo

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

type redirectTransport struct {
	t      *testing.T
	server string
}

func (rt redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.String() != publishedTemplateURL || req.Header.Get("Authorization") != "" {
		rt.t.Error("发布地址错误或夹带认证信息")
	}
	target, _ := url.Parse(rt.server)
	r := req.Clone(req.Context())
	r.URL = target
	return http.DefaultTransport.RoundTrip(r)
}

func snapshotForTest(t *testing.T) Template {
	t.Helper()
	b, err := LoadTemplate(t.Context(), "builtin", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTemplateSources(t *testing.T) {
	want := snapshotForTest(t).Snapshot
	if bytes.Contains(want, []byte("example.com")) || bytes.Contains(want, []byte("机场A")) {
		t.Fatal("快照保留了样例")
	}
	custom := strings.ReplaceAll(string(builtinTemplate), "example.com", "private.invalid")
	got, err := LoadTemplate(t.Context(), "custom", []byte("secret: never-copy\n"+custom), nil)
	if err != nil || !bytes.Equal(got.Snapshot, want) {
		t.Fatal("自定义模板未正确净化", err)
	}
	sampled, e := Build([]byte(custom), got, nil, Change{})
	if e != nil || len(sampled.Issues) != 2 || sampled.Issues[0].Reason != "sample_subscription" || sampled.Data != nil {
		t.Fatal("样例文件被当作实际订阅接管", e, sampled.Issues)
	}
	for _, invalid := range []string{
		strings.Replace(custom, "User-Agent:", "Authorization:", 1),
		strings.Replace(custom, "type: http", "type: file", 1),
		strings.Replace(custom, "[定量・机场B]", "[按月・机场B]", 1),
		strings.Replace(custom, "dns:", "wrong:", 1),
		strings.Replace(custom, "- 自动选择-按月", "- 不存在", 1),
		strings.Replace(custom, "- 自动选择-按月", "- 默认代理", 1),
		custom + "\n---\na: b", custom + "\nrules: []", strings.Repeat(" ", maxBytes+1),
	} {
		if _, err := LoadTemplate(t.Context(), "custom", []byte(invalid), nil); err == nil || strings.Contains(err.Error(), "private.invalid") {
			t.Fatal("无效模板被接受或错误泄密", err)
		}
	}
	for _, mode := range []string{"valid", "redirect", "large", "missing"} {
		t.Run(mode, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch mode {
				case "redirect":
					http.Redirect(w, r, "/unsafe", 302)
				case "large":
					w.Write(bytes.Repeat([]byte("x"), maxBytes+1))
				case "missing":
					w.WriteHeader(404)
				default:
					w.Write(builtinTemplate)
				}
			}))
			defer s.Close()
			b, err := LoadTemplate(t.Context(), "github", nil, redirectTransport{t, s.URL})
			if mode == "valid" && (err != nil || !bytes.Equal(b.Snapshot, want)) || mode != "valid" && err == nil {
				t.Fatal(mode, err)
			}
		})
	}
}

func TestMigrationDecisions(t *testing.T) {
	snapshot := snapshotForTest(t)
	for _, bad := range []string{"a: 1\na: 2", "a: {x: 1, x: 2}", "a: 1\n---\nb: 2", "a: *missing", "a: &a [*a]"} {
		if _, err := Inspect([]byte(bad)); err == nil {
			t.Fatalf("接受非法 YAML %q", bad)
		}
	}
	raw := []byte(`secret: sample-secret
authentication: [alice:pass]
mixed-port: 1234
allow-lan: true
tun: {enable: true}
external-controller: 127.0.0.1:8888
external-ui: ./panel
geodata-mode: true
sniffer: {enable: false}
defaults: &base {type: http, path: ./cache}
proxy-providers:
  a: {<<: *base, url: https://subscription.invalid/a, header: {Authorization: [danger]}}
  b: {<<: *base, url: https://subscription.invalid/b}
  c: {type: file, path: c}
  d: {type: inline, payload: []}
`)
	c, err := Build(raw, snapshot, nil, Change{})
	if err != nil || c.Data != nil || len(c.Issues) != 6 || !c.Providers[0].NeedsKind {
		t.Fatal(err, c.Preview)
	}
	b, _ := json.Marshal(c)
	for _, secret := range []string{"danger", "sample-secret", "alice:pass", "subscription.invalid"} {
		if bytes.Contains(b, []byte(secret)) {
			t.Fatal("预览泄露了私有字段")
		}
	}
	ch := Change{Kinds: map[string]string{"a": "monthly", "b": "quota"}, Discard: []string{"c", "d"}}
	c, err = Build(raw, snapshot, nil, ch)
	if err != nil || !slices.Contains(c.Issues, Issue{"a", "header"}) || !slices.Contains(c.Issues, Issue{"b", "shared_path"}) {
		t.Fatal(c.Issues, err)
	}
	ch.Reset = []string{"a", "b"}
	c, err = Build(raw, snapshot, nil, ch)
	if err != nil || len(c.Issues) > 0 || len(c.Providers) != 2 {
		t.Fatal(err, c.Preview)
	}
	root, _ := parseConfig(c.Data)
	orig, _ := parseConfig(raw)
	for _, k := range c.Preserved {
		if k != "other" && !sameValue(field(root, k), field(orig, k)) {
			t.Fatalf("部署字段变化 %s", k)
		}
	}
	ps := field(root, "proxy-providers")
	if value(field(ps, "按月・a"), "path") == value(field(ps, "定量・b"), "path") || bytes.Contains(c.Data, []byte("danger")) {
		t.Fatal("缓存路径冲突或未处理定制请求头")
	}
	blocked, err := Build([]byte("proxies: [{name: local}]"), snapshot, nil, Change{})
	if err != nil || blocked.Data != nil || len(blocked.Issues) != 1 {
		t.Fatal("静态节点必须阻止接管")
	}
	kept, err := Build([]byte("proxies: [{name: local}]\nproxy-providers:\n  A: {type: http, url: https://private.invalid/a, override: {additional-prefix: '[按月・A] '}}"), snapshot, nil, Change{KeepStatic: true})
	if err != nil || len(kept.Issues) > 0 || !bytes.Contains(kept.Data, []byte("name: local")) || kept.Providers[0].Kind != "monthly" {
		t.Fatal("未保留明确接受的静态节点或误判前缀", err, kept.Issues)
	}
}

func TestEmptyGroupsAndRebuild(t *testing.T) {
	snapshot := snapshotForTest(t)
	add := Change{Operation: "add", Name: "A", Kind: "monthly", URL: "https://private.invalid/one"}
	one, err := Build(nil, snapshot, nil, add)
	if err != nil || len(one.Issues) > 0 {
		t.Fatal(err, one.Issues)
	}
	if _, err = Build(one.Data, snapshot, nil, add); err == nil {
		t.Fatal("接受同类型同名订阅")
	}
	add.Kind = "quota"
	two, err := Build(one.Data, snapshot, nil, add)
	if err != nil || len(two.Providers) != 2 {
		t.Fatal(err, two.Preview)
	}
	oneAgain, err := Build(two.Data, snapshot, nil, Change{Operation: "delete", Name: "定量・A"})
	if slices.Contains(oneAgain.AffectedGroups, "自动选择-按月") || !slices.Contains(oneAgain.AffectedGroups, "自动选择-定量") {
		t.Fatal("影响范围未区分计费类型")
	}
	if err != nil || !bytes.Equal(oneAgain.Data, one.Data) {
		t.Fatal("删除其他订阅改变了原订阅", err, oneAgain.Issues)
	}
	empty, err := Build(one.Data, snapshot, nil, Change{Operation: "delete", Name: "按月・A"})
	if err != nil || !empty.LastProvider || len(empty.AffectedGroups) == 0 {
		t.Fatal(err, empty.Preview)
	}
	parsed, err := parseConfig(empty.Data)
	if err != nil {
		t.Fatal(err)
	}
	tpl, _ := parseConfig(snapshot.Snapshot)
	for _, key := range []string{"x-auto", "x-select", "rules"} {
		if !sameValue(field(parsed, key), field(tpl, key)) {
			t.Fatal("污染模板字段", key)
		}
	}
	for i, g := range field(parsed, "proxy-groups").Content {
		before := field(tpl, "proxy-groups").Content[i]
		if field(before, "proxies") != nil {
			if !sameValue(before, g) {
				t.Fatal("有固定来源的组不应改变", i)
			}
		} else if p := field(g, "proxies"); p == nil || len(p.Content) != 1 || p.Content[0].Value != "REJECT" {
			t.Fatal("空组缺少保护", i)
		}
	}
	add.Kind = "monthly"
	restored, err := Build(empty.Data, snapshot, nil, add)
	if err != nil || !bytes.Equal(restored.Data, one.Data) {
		t.Fatal("未按快照完整恢复", err)
	}
}

func TestReplaceAndGuardedRollback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	old, next := []byte("# original\r\nport: 1\r\n"), []byte("port: 2\n")
	if err := os.WriteFile(path, old, 0644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0666); err != nil {
			t.Fatal(err)
		}
	}
	if err := Replace(t.Context(), path, Digest(old), next, filepath.Join(dir, "missing")); err == nil || CheckFile(path, Digest(old)) != nil {
		t.Fatal("校验失败覆盖了原文件")
	}
	t.Setenv("PATH", dir)
	if err := Replace(t.Context(), path, Digest(old), next, ""); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0664 {
		t.Fatal(info.Mode())
	}
	external := []byte("port: 3")
	if err := os.WriteFile(path, external, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Replace(t.Context(), path, Digest(next), old, ""); err == nil || CheckFile(path, Digest(external)) != nil {
		t.Fatal("回滚覆盖了外部编辑")
	}
}

// TestMain 让测试程序的子进程充当跨平台校验器，无需安装 Mihomo 或 Unix Shell。
func TestMain(m *testing.M) {
	mode := os.Getenv("NB_TEST_MIHOMO_VALIDATOR")
	if mode == "" {
		os.Exit(m.Run())
	}
	args := os.Args[1:]
	if len(args) != 5 || args[0] != "-t" || args[1] != "-d" || args[3] != "-f" || filepath.Dir(args[4]) != args[2] {
		os.Exit(2)
	}
	data, err := os.ReadFile(args[4])
	if err != nil || string(data) != "port: 2\n" {
		os.Exit(2)
	}
	if mode == "reject" {
		_, _ = os.Stderr.WriteString("confidential")
		os.Exit(1)
	}
	if mode != "edit" || os.WriteFile(filepath.Join(args[2], "config.yaml"), []byte("port: 3\n"), 0600) != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

// TestValidatorFailureAndConcurrentEdit 验证校验拒绝或校验期间发生外部编辑都会中止替换。
func TestValidatorFailureAndConcurrentEdit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	validator := filepath.Join(dir, "mihomo")
	if runtime.GOOS == "windows" {
		validator += ".exe"
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(validator, binary, 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte("port: 1\n")
	if err := os.WriteFile(path, original, 0640); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	for _, mode := range []string{"reject", "edit"} {
		t.Setenv("NB_TEST_MIHOMO_VALIDATOR", mode)
		err := Replace(t.Context(), path, Digest(original), []byte("port: 2\n"), "")
		if err == nil || strings.Contains(err.Error(), "confidential") {
			t.Fatal("校验失败未阻止写入或泄露输出", err)
		}
		want := original
		if mode == "edit" {
			want = []byte("port: 3\n")
		}
		if CheckFile(path, Digest(want)) != nil {
			t.Fatal("校验期间的文件被错误覆盖")
		}
	}
}
