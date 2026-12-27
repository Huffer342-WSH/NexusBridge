package mihomo

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// 内置模板是 routing-rules 仓库生成的公开样例，不包含实际订阅。
//
//go:embed mihomo-provider-template.yaml
var builtinTemplate []byte

const publishedTemplateURL = "https://raw.githubusercontent.com/Huffer342-WSH/routing-rules/refs/heads/configs/mihomo-provider-template.yaml"

const maxBytes = 512 << 10

// Template 仅持久化净化后的快照。样例地址指纹只在本次导入时用于识别误选的样例文件。
type Template struct {
	Snapshot []byte `json:"-"`
	examples [2]string
}

// LoadTemplate 从固定来源读取并校验模板，移除样例订阅及部署字段。
func LoadTemplate(ctx context.Context, source string, custom []byte, transport http.RoundTripper) (Template, error) {
	var result Template
	data := builtinTemplate
	switch source {
	case "", "builtin":
	case "custom":
		data = custom
	case "github":
		client := http.Client{
			Transport:     transport,
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, publishedTemplateURL, nil)
		if err != nil {
			return Template{}, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return Template{}, errors.New("无法获取 GitHub 模板，请检查网络或选择内置模板")
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return Template{}, fmt.Errorf("GitHub 模板下载失败（HTTP %d）", resp.StatusCode)
		}
		data, err = io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		if err != nil || len(data) > maxBytes {
			return Template{}, errors.New("GitHub 模板读取失败或超过 512 KiB")
		}
	default:
		return Template{}, errors.New("不支持的模板来源")
	}
	if len(data) > maxBytes {
		return Template{}, errors.New("模板超过 512 KiB")
	}
	root, err := parseConfig(data)
	if err != nil {
		return Template{}, err
	}
	snapshot := mapping()
	examples := field(root, "proxy-providers")
	if examples == nil || examples.Kind != yaml.MappingNode || len(examples.Content) != 4 {
		return Template{}, errors.New("模板需要按月和定量两个 HTTP 样例")
	}
	recipes := mapping()
	var urls []string
	for i := 1; i < len(examples.Content); i += 2 {
		p := examples.Content[i]
		kind, name := identity("", p)
		address := value(p, "url")
		if kind == "" || !validName(name) || strings.Contains(name, "]") || field(recipes, kind) != nil || value(p, "type") != "http" || !validURL(address) {
			return Template{}, errors.New("按月或定量 HTTP 样例无效")
		}
		if h := field(p, "header"); h != nil {
			if h.Kind != yaml.MappingNode {
				return Template{}, errors.New("样例请求头无效")
			}
			for j := 0; j < len(h.Content); j += 2 {
				if !strings.EqualFold(h.Content[j].Value, "User-Agent") {
					return Template{}, errors.New("模板样例仅支持 User-Agent 请求头，请移除私有凭据")
				}
			}
		}
		if field(p, "payload") != nil || field(p, "secret") != nil {
			return Template{}, errors.New("HTTP 样例不允许内联节点或密钥")
		}
		result.examples[len(urls)] = Digest([]byte(address))
		urls = append(urls, address)
		remove(p, "url")
		remove(p, "path")
		remove(field(p, "override"), "additional-prefix")
		put(recipes, kind, p)
	}
	put(snapshot, "proxy-providers", recipes)
	for _, key := range routingKeys {
		if n := field(root, key); n != nil {
			put(snapshot, key, n)
		}
	}
	if err := validateTemplate(snapshot); err != nil {
		return Template{}, err
	}
	data, err = encode(snapshot)
	if err != nil {
		return Template{}, err
	}
	if len(data) > 2<<20 {
		return Template{}, errors.New("模板展开后过大")
	}
	for _, address := range urls {
		if strings.Contains(string(data), address) {
			return Template{}, errors.New("模板在其他字段引用了样例订阅")
		}
	}
	result.Snapshot = data
	return result, nil
}

var routingKeys = []string{"x-select", "x-auto", "proxy-groups", "rule-providers", "rules", "dns"}

func validateTemplate(root *yaml.Node) error {
	for _, key := range routingKeys {
		kind := yaml.MappingNode
		if key == "rules" || key == "proxy-groups" {
			kind = yaml.SequenceNode
		}
		if n := field(root, key); n == nil || n.Kind != kind || len(n.Content) == 0 {
			return fmt.Errorf("模板缺少有效的 %s", key)
		}
	}
	for _, kind := range []string{"monthly", "quota"} {
		p := field(field(root, "proxy-providers"), kind)
		if value(p, "type") != "http" || field(p, "url") != nil || field(p, "override") == nil || field(p, "override").Kind != yaml.MappingNode {
			return errors.New("模板快照中的订阅样式无效")
		}
	}
	return validateGroups(root)
}

func validateGroups(root *yaml.Node) error {
	known := map[string]bool{"DIRECT": true, "REJECT": true, "REJECT-DROP": true, "PASS": true, "COMPATIBLE": true}
	groups := field(root, "proxy-groups").Content
	edges := map[string][]string{}
	for _, g := range groups {
		name := value(g, "name")
		if !validName(name) || known[name] || value(g, "type") == "" {
			return errors.New("代理组名称重复或格式无效")
		}
		known[name] = true
		// 动态订阅不能依赖易失的样例键，统一使用 include-all-providers。
		if use := field(g, "use"); use != nil && (use.Kind != yaml.SequenceNode || len(use.Content) > 0) {
			return errors.New("代理组不能引用固定订阅，请改用 include-all-providers")
		}
		if proxies := field(g, "proxies"); proxies != nil {
			if proxies.Kind != yaml.SequenceNode {
				return errors.New("组内 proxies 必须是列表")
			}
			for _, p := range proxies.Content {
				edges[name] = append(edges[name], p.Value)
			}
		}
		if len(edges[name]) == 0 && !includesProviders(g) {
			return errors.New("代理组没有可用来源")
		}
	}
	visiting, done := map[string]bool{}, map[string]bool{}
	var check func(string) bool
	check = func(name string) bool {
		if !known[name] || visiting[name] {
			return false
		}
		if done[name] {
			return true
		}
		visiting[name] = true
		for _, ref := range edges[name] {
			if !check(ref) {
				return false
			}
		}
		visiting[name] = false
		done[name] = true
		return true
	}
	for name := range edges {
		if !check(name) {
			return errors.New("代理组存在循环或悬空引用")
		}
	}
	for _, rule := range field(root, "rules").Content {
		parts := strings.Split(rule.Value, ",")
		if parts[len(parts)-1] == "no-resolve" {
			parts = parts[:len(parts)-1]
		}
		if len(parts) < 2 || !known[strings.TrimSpace(parts[len(parts)-1])] {
			return errors.New("规则引用了未知代理组")
		}
		if parts[0] == "RULE-SET" && (len(parts) < 3 || field(field(root, "rule-providers"), parts[1]) == nil) {
			return errors.New("规则引用了未知规则集")
		}
	}
	return nil
}

func includesProviders(g *yaml.Node) bool {
	return value(g, "include-all-providers") == "true" || value(g, "include-all") == "true"
}
