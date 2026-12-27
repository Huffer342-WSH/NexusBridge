package mihomo

import (
	"errors"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Change 描述本次生成所需的迁移决定或单条订阅变更。Name 在编辑和删除时是完整键。
type Change struct {
	KeepStatic bool              `json:"keep_static,omitempty"`
	Kinds      map[string]string `json:"kinds,omitempty"`
	Reset      []string          `json:"reset,omitempty"`
	Discard    []string          `json:"discard,omitempty"`
	Operation  string            `json:"operation,omitempty"`
	Name       string            `json:"name,omitempty"`
	Kind       string            `json:"kind,omitempty"`
	URL        string            `json:"url,omitempty"`
}

// Issue 仅标识需要处理的对象和问题类别，不返回原始配置值。
type Issue struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Preview 汇总将保留和替换的字段、迁移结果以及删除影响。
type Preview struct {
	Discarded      []string   `json:"discarded,omitempty"`
	Reset          []string   `json:"reset,omitempty"`
	Preserved      []string   `json:"preserved"`
	Replaced       []string   `json:"replaced"`
	Providers      []Provider `json:"providers"`
	Issues         []Issue    `json:"issues"`
	AffectedGroups []string   `json:"affected_groups,omitempty"`
	LastProvider   bool       `json:"last_provider"`
	Groups         int        `json:"groups"`
	Rules          int        `json:"rules"`
	Changed        []string   `json:"changed,omitempty"`
}

// Candidate 将待写入字节与可安全展示的预览分离。
type Candidate struct {
	Preview
	Data []byte `json:"-"`
}

// Inventory 描述配置文件中的订阅和代理组，不包含连接凭据。
type Inventory struct {
	Providers []Provider `json:"providers"`
	Groups    []string   `json:"groups"`
}

// Inspect 读取启动配置的可展示信息。
func Inspect(data []byte) (Inventory, error) {
	var result Inventory
	if data == nil {
		return result, nil
	}
	root, err := parseConfig(data)
	if err != nil {
		return result, err
	}
	ps, err := providerMap(root)
	if err != nil {
		return result, err
	}
	result.Providers, err = listProviders(ps)
	if gs := field(root, "proxy-groups"); gs != nil {
		for _, g := range gs.Content {
			if name := value(g, "name"); validName(name) {
				result.Groups = append(result.Groups, name)
			}
		}
	}
	return result, err
}

func validName(s string) bool {
	return strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "\r\n\x00") && !strings.Contains(s, "://")
}

func safeType(s string) string {
	switch s {
	case "http", "inline", "file":
		return s
	}
	return "unknown"
}

func validURL(s string) bool {
	u, err := url.ParseRequestURI(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && !strings.ContainsAny(s, " \t\r\n")
}

var labels = map[string]string{"monthly": "按月", "quota": "定量"}

func identity(key string, p *yaml.Node) (string, string) {
	prefix := strings.TrimSpace(value(field(p, "override"), "additional-prefix"))
	for kind, label := range labels {
		if name, ok := strings.CutPrefix(key, label+"・"); ok {
			return kind, strings.TrimSpace(name)
		}
	}
	for kind, label := range labels {
		if name, ok := strings.CutPrefix(prefix, "["+label+"・"); ok && strings.HasSuffix(name, "]") && len(name) > 1 {
			if key == "" {
				key = strings.TrimSuffix(name, "]")
			}
			return kind, strings.TrimSpace(key)
		}
	}
	return "", strings.TrimSpace(key)
}

func makeProvider(t *yaml.Node, kind, name, address string, budget *int) (*yaml.Node, error) {
	if labels[kind] == "" || !validName(name) || strings.Contains(name, "]") || !validURL(address) {
		return nil, errors.New("请提供有效的订阅名称、计费类型及 HTTP(S) 地址")
	}
	p, err := expand(field(field(t, "proxy-providers"), kind), 0, budget)
	if err != nil {
		return nil, err
	}
	key := labels[kind] + "・" + name
	put(p, "url", stringNode(address))
	put(p, "path", stringNode("./providers/"+Digest([]byte(key+"\x00"+address))+".yaml"))
	put(field(p, "override"), "additional-prefix", stringNode("["+key+"] "))
	return p, nil
}

// incompatible 检查旧订阅中模板重建会丢失的定制字段。
func incompatible(old, expected *yaml.Node) string {
	for i := 0; i < len(old.Content); i += 2 {
		k, v := old.Content[i].Value, old.Content[i+1]
		switch k {
		case "url", "type", "path":
			continue
		case "override":
			// 模板补充缺省字段不会丢失用户配置，只比较旧文件明确指定的值。
			if v.Kind != yaml.MappingNode {
				return "override"
			}
			for j := 0; j < len(v.Content); j += 2 {
				key := v.Content[j].Value
				if !sameValue(v.Content[j+1], field(field(expected, k), key)) {
					return "override"
				}
			}
			continue
		}
		if !sameValue(v, field(expected, k)) {
			if k == "header" {
				return "header"
			}
			return "custom_options"
		}
	}
	return ""
}

func sameValue(a, b *yaml.Node) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Kind != b.Kind || a.ShortTag() != b.ShortTag() || a.Value != b.Value || len(a.Content) != len(b.Content) {
		return false
	}
	if a.Kind == yaml.MappingNode {
		for i := 0; i < len(a.Content); i += 2 {
			if !sameValue(a.Content[i+1], field(b, a.Content[i].Value)) {
				return false
			}
		}
	} else {
		for i, c := range a.Content {
			if !sameValue(c, b.Content[i]) {
				return false
			}
		}
	}
	return true
}

// Build 从当前文件和固定快照生成候选。存在未处理项时只返回预览，不产生可写字节。
// previous 用于升级时识别旧模板生成的字段，避免将其误判为用户定制。
func Build(data []byte, template Template, previous []byte, ch Change) (Candidate, error) {
	snapshot := template.Snapshot
	var c Candidate
	t, err := parseConfig(snapshot)
	if err != nil {
		return c, err
	}
	if err = validateTemplate(t); err != nil {
		return c, err
	}
	oldTemplate := t
	if previous != nil && Digest(previous) != Digest(snapshot) {
		oldTemplate, err = parseConfig(previous)
		if err != nil {
			return c, err
		}
		if err = validateTemplate(oldTemplate); err != nil {
			return c, err
		}
	}
	root := mapping()
	if data != nil {
		root, err = parseConfig(data)
		if err != nil {
			return c, err
		}
	} else {
		put(root, "allow-lan", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"})
		put(root, "mixed-port", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "7890"})
	}
	if static := field(root, "proxies"); static != nil && static.ShortTag() != "!!null" && (static.Kind != yaml.SequenceNode || len(static.Content) > 0 && !ch.KeepStatic) {
		c.Issues = append(c.Issues, Issue{"proxies", "static_proxies"})
	}
	c.Replaced = append(slices.Clone(routingKeys), "proxy-providers")
	for i := 0; i < len(root.Content); i += 2 {
		k := root.Content[i].Value
		if !slices.Contains(c.Replaced, k) {
			if !slices.Contains(deploymentKeys, k) {
				k = "other"
			}
			if !slices.Contains(c.Preserved, k) {
				c.Preserved = append(c.Preserved, k)
			}
		}
	}
	old, err := providerMap(root)
	if err != nil {
		return c, err
	}
	entries, err := listProviders(old)
	if err != nil {
		return c, err
	}
	providers := mapping()
	outputBudget, comparisonBudget := expansionLimit, expansionLimit
	paths := map[string]bool{}
	found := false
	deletedKind := ""
	add := func(kind, name, address string) error {
		key := labels[kind] + "・" + name
		if field(providers, key) != nil {
			return errors.New("同一计费类型下订阅名称重复")
		}
		p, e := makeProvider(t, kind, name, address, &outputBudget)
		if e != nil {
			return e
		}
		put(providers, key, p)
		return nil
	}
	for i, entry := range entries {
		key, p := entry.Name, old.Content[2*i+1]
		if slices.Contains(ch.Discard, key) {
			c.Discarded = append(c.Discarded, key)
			continue
		}
		issue := func(reason string) { c.Issues = append(c.Issues, Issue{key, reason}) }
		address := value(p, "url")
		if slices.Contains(template.examples[:], Digest([]byte(address))) {
			issue("sample_subscription")
			continue
		}
		if entry.Type != "http" || !validURL(address) {
			issue("unsupported_provider")
			continue
		}
		reset := slices.Contains(ch.Reset, key)
		if reset {
			c.Reset = append(c.Reset, key)
		} else if path := value(p, "path"); path != "" {
			path = strings.ToLower(filepath.Clean(strings.ReplaceAll(path, "\\", "/")))
			if paths[path] {
				issue("shared_path")
			}
			paths[path] = true
		}
		kind, name := identity(key, p)
		if kind == "" {
			kind = ch.Kinds[key]
		}
		if labels[kind] == "" {
			issue("needs_kind")
			recipes := field(oldTemplate, "proxy-providers")
			h := field(p, "header")
			if !reset && h != nil && !sameValue(h, field(field(recipes, "monthly"), "header")) && !sameValue(h, field(field(recipes, "quota"), "header")) {
				issue("header")
			}
			continue
		}
		expected, e := makeProvider(oldTemplate, kind, name, address, &comparisonBudget)
		if e != nil {
			return c, e
		}
		if !reset {
			if reason := incompatible(p, expected); reason != "" {
				issue(reason)
			}
		}
		if key == ch.Name {
			found = true
			if ch.Operation == "delete" {
				deletedKind = kind
				continue
			}
			if ch.Operation == "edit" && strings.TrimSpace(ch.URL) != "" {
				address = strings.TrimSpace(ch.URL)
			}
		}
		if err = add(kind, name, address); err != nil {
			return c, err
		}
	}
	switch ch.Operation {
	case "add":
		if err = add(ch.Kind, strings.TrimSpace(ch.Name), strings.TrimSpace(ch.URL)); err != nil {
			return c, err
		}
	case "delete", "edit":
		if !found {
			return c, errors.New("未找到该订阅")
		}
	case "":
	default:
		return c, errors.New("不支持的订阅操作")
	}
	if len(c.Issues) > 0 {
		c.Providers = entries
		return c, nil
	}
	c.Providers, err = listProviders(providers)
	if err != nil {
		return c, err
	}
	groups := field(t, "proxy-groups")
	c.Groups, c.Rules = len(groups.Content), len(field(t, "rules").Content)
	c.LastProvider = ch.Operation == "delete" && len(c.Providers) == 0
	for _, g := range groups.Content {
		if !includesProviders(g) {
			continue
		}
		if ch.Operation == "delete" && (c.LastProvider || mayIncludeKind(g, deletedKind)) {
			c.AffectedGroups = append(c.AffectedGroups, value(g, "name"))
		}
		if proxies := field(g, "proxies"); len(c.Providers) == 0 && (proxies == nil || len(proxies.Content) == 0) {
			put(g, "proxies", &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle, Content: []*yaml.Node{stringNode("REJECT")}})
		}
	}
	put(root, "proxy-providers", providers)
	for _, key := range routingKeys {
		put(root, key, field(t, key))
	}
	c.Data, err = encode(root)
	if err != nil {
		return c, err
	}
	if _, err = Inspect(c.Data); err != nil {
		return Candidate{}, err
	}
	c.Changed = Diff(Fingerprints(data), c.Data)
	return c, nil
}

// mayIncludeKind 只排除明确限定另一计费前缀的组，任意自定义正则保守展示。
func mayIncludeKind(g *yaml.Node, kind string) bool {
	filter := strings.TrimPrefix(value(g, "filter"), "(?i)")
	for k, label := range labels {
		if k != kind && strings.HasPrefix(filter, "^\\["+label+"・") {
			return false
		}
	}
	return true
}

var deploymentKeys = []string{"mixed-port", "port", "socks-port", "redir-port", "tproxy-port", "allow-lan", "bind-address", "authentication", "secret", "external-controller", "external-controller-tls", "external-ui", "external-ui-url", "tun", "geodata-mode", "geox-url", "sniffer", "mode", "log-level", "ipv6", "proxies"}

// Fingerprints 只存储固定字段类别的摘要，未知部署字段统一归并。
func Fingerprints(data []byte) map[string]string {
	result := map[string]string{}
	if data == nil {
		return result
	}
	root, err := parseConfig(data)
	if err != nil {
		return map[string]string{"invalid_yaml": Digest(data)}
	}
	for i := 0; i < len(root.Content); i += 2 {
		key := root.Content[i].Value
		if key != "proxy-providers" && !slices.Contains(routingKeys, key) && !slices.Contains(deploymentKeys, key) {
			key = "other"
		}
		b, _ := yaml.Marshal(root.Content[i+1])
		result[key] = Digest(append([]byte(result[key]+root.Content[i].Value), b...))
	}
	return result
}

// Diff 仅列出发生变化的字段类别，原始字节变化由调用方单独比对。
func Diff(before map[string]string, current []byte) []string {
	after := Fingerprints(current)
	var changed []string
	for k, v := range before {
		if after[k] != v {
			changed = append(changed, k)
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			changed = append(changed, k)
		}
	}
	slices.Sort(changed)
	return changed
}
