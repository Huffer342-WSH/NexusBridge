// Package mihomo 提供 Mihomo 配置目录解析与 Provider 安全写入。
package mihomo

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const configFilename = "config.yaml"

// 每个节点和每 64 字节标量各消耗一份展开额度。
const expansionLimit = 200000

// Provider 描述可对外展示的 Provider 元数据。
type Provider struct {
	Name      string `json:"name"`
	Kind      string `json:"kind,omitempty"`
	NeedsKind bool   `json:"needs_kind,omitempty"`
	Type      string `json:"type,omitempty"`
	Nodes     int    `json:"nodes"`
	UpdatedAt string `json:"updated_at,omitempty"`
	HasURL    bool   `json:"has_url"`
}

// Settings 描述 Mihomo 配置目录与 Provider 列表。
type Settings struct {
	ConfigDir        string     `json:"config_dir"`
	DefaultConfigDir string     `json:"default_config_dir"`
	ConfigPath       string     `json:"config_path"`
	Providers        []Provider `json:"providers"`
	ConfigExists     bool       `json:"config_exists"`
	BackupPath       string     `json:"backup_path,omitempty"`
}

// AddProviderRequest 描述新增 Provider 的订阅和模板选项。
type AddProviderRequest struct {
	ConfigDir      string `json:"config_dir"`
	Name           string `json:"name"`
	URL            string `json:"url"`
	Kind           string `json:"kind,omitempty"`
	TemplateSource string `json:"template_source,omitempty"`
	ApplyTemplate  bool   `json:"apply_template,omitempty"`
}

// DefaultConfigDir 返回 Mihomo 的默认配置目录。
func DefaultConfigDir() (string, error) {
	if configured := strings.TrimSpace(os.Getenv("NEXUSBRIDGE_MIHOMO_CONFIG_DIR")); configured != "" {
		return resolveConfigDir(configured)
	}
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve mihomo home directory: %w", err)
	}
	homeDefault := filepath.Join(homeDir, ".config", "mihomo")
	if _, err := os.Stat(homeDefault); err == nil || !errors.Is(err, os.ErrNotExist) {
		return filepath.Clean(homeDefault), nil
	}
	if xdgConfigHome := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdgConfigHome != "" {
		return filepath.Join(xdgConfigHome, "mihomo"), nil
	}
	return filepath.Clean(homeDefault), nil
}

// Load 读取 Provider 元数据。没有配置文件时仅返回目录信息，等待用户确认初始化。
func Load(configDir string) (Settings, error) {
	dir, defaultDir, err := resolveRequestedConfigDir(configDir)
	if err != nil {
		return Settings{}, err
	}
	settings := Settings{
		ConfigDir: dir, DefaultConfigDir: defaultDir, ConfigPath: filepath.Join(dir, configFilename),
		Providers: []Provider{},
	}
	if info, err := os.Stat(dir); err != nil {
		if errors.Is(err, os.ErrNotExist) && dir == defaultDir {
			return settings, nil
		}
		return Settings{}, fmt.Errorf("无法读取 Mihomo 目录：%w", err)
	} else if !info.IsDir() {
		return Settings{}, errors.New("请选择 Mihomo 配置目录")
	}
	data, err := ReadFile(settings.ConfigPath)
	if err != nil || data == nil {
		return settings, err
	}
	inventory, err := Inspect(data)
	settings.ConfigExists = true
	settings.Providers = inventory.Providers
	return settings, err
}

func resolveRequestedConfigDir(configDir string) (string, string, error) {
	defaultDir, err := DefaultConfigDir()
	if err != nil {
		return "", "", err
	}
	if strings.TrimSpace(configDir) == "" {
		return defaultDir, defaultDir, nil
	}
	resolvedDir, err := resolveConfigDir(configDir)
	if err != nil {
		return "", "", err
	}
	return resolvedDir, defaultDir, nil
}

func resolveConfigDir(configDir string) (string, error) {
	value := strings.TrimSpace(configDir)
	if value == "" {
		return "", errors.New("mihomo config directory is required")
	}
	if value == "~" || strings.HasPrefix(value, "~/") || strings.HasPrefix(value, `~\`) {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve mihomo home directory: %w", err)
		}
		if value == "~" {
			value = homeDir
		} else {
			value = filepath.Join(homeDir, value[2:])
		}
	}
	resolved, err := filepath.Abs(value)
	if err != nil {
		return "", fmt.Errorf("resolve mihomo config directory: %w", err)
	}
	return filepath.Clean(resolved), nil
}

// parseConfig 拒绝多文档或重复键，避免编辑配置时丢失内容。解析错误不回显订阅信息。
func parseConfig(data []byte) (*yaml.Node, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("Mihomo 配置必须是有效的 YAML 映射")
	}
	if decoder.Decode(&yaml.Node{}) != io.EOF {
		return nil, errors.New("Mihomo 配置只能包含一个 YAML 文档")
	}
	if err := validateKeys(doc.Content[0]); err != nil {
		return nil, err
	}
	budget := expansionLimit
	root, err := expand(doc.Content[0], 0, &budget)
	if err != nil {
		return nil, err
	}
	// 保留自定义模板的原始分组锚点名；具体组和订阅已独立展开。
	for _, key := range []string{"x-select", "x-auto"} {
		if original := field(doc.Content[0], key); original != nil {
			field(root, key).Anchor = original.Anchor
		}
	}
	return root, nil
}

func validateKeys(node *yaml.Node) error {
	if node.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode || seen[key.Value] {
				return errors.New("Mihomo 配置中存在重复或无效的键")
			}
			seen[key.Value] = true
		}
	}
	for _, child := range node.Content {
		if err := validateKeys(child); err != nil {
			return err
		}
	}
	return nil
}

func stringNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func field(node *yaml.Node, name string) *yaml.Node {
	if node != nil && node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == name {
				return node.Content[i+1]
			}
		}
	}
	return nil
}

// providerMap 同时兼容未声明的配置、空映射和容器默认的空值。
func providerMap(root *yaml.Node) (*yaml.Node, error) {
	providers := field(root, "proxy-providers")
	if providers == nil {
		providers = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		root.Content = append(root.Content, stringNode("proxy-providers"), providers)
	} else if providers.ShortTag() == "!!null" {
		*providers = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	} else if providers.Kind != yaml.MappingNode {
		return nil, errors.New("proxy-providers 必须是 YAML 映射")
	}
	return providers, nil
}

func listProviders(node *yaml.Node) ([]Provider, error) {
	result := make([]Provider, 0, len(node.Content)/2)
	for i := 0; i < len(node.Content); i += 2 {
		name, p := node.Content[i].Value, node.Content[i+1]
		if p.Kind != yaml.MappingNode || !validName(name) {
			return nil, errors.New("Provider 名称或格式无效")
		}
		kind, _ := identity(name, p)
		typ := value(p, "type")
		result = append(result, Provider{Name: name, Kind: kind, NeedsKind: typ == "http" && kind == "", Type: safeType(typ), HasURL: value(p, "url") != ""})
	}
	return result, nil
}

// Digest 计算原始字节摘要，空字符串专指文件不存在。
func Digest(data []byte) string {
	if data == nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func value(node *yaml.Node, key string) string {
	if n := field(node, key); n != nil && n.Kind == yaml.ScalarNode && n.ShortTag() != "!!null" {
		return n.Value
	}
	return ""
}

func put(node *yaml.Node, key string, val *yaml.Node) {
	if old := field(node, key); old != nil {
		*old = *val
		return
	}
	node.Content = append(node.Content, stringNode(key), val)
}

func remove(node *yaml.Node, key string) {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			node.Content = append(node.Content[:i], node.Content[i+2:]...)
			return
		}
	}
}

func mapping() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"} }

// expand 在编辑前展开别名与合并键。显式字段优先，合并序列中先出现的值优先。
// 每次引用都产生独立节点，限制展开规模以拒绝循环和指数放大的别名。
func expand(n *yaml.Node, depth int, budget *int) (*yaml.Node, error) {
	if n != nil {
		*budget -= 1 + len(n.Value)/64
	}
	if n == nil || depth > 100 || *budget < 0 {
		return nil, errors.New("YAML 引用循环或内容过于复杂")
	}
	if n.Kind == yaml.AliasNode {
		return expand(n.Alias, depth+1, budget)
	}
	out := *n
	out.Anchor, out.HeadComment, out.LineComment, out.FootComment = "", "", "", ""
	out.Content = nil
	if n.Kind != yaml.MappingNode {
		for _, child := range n.Content {
			item, err := expand(child, depth+1, budget)
			if err != nil {
				return nil, err
			}
			out.Content = append(out.Content, item)
		}
		return &out, nil
	}
	var merges []*yaml.Node
	explicit := map[string]bool{}
	for i := 0; i < len(n.Content); i += 2 {
		key := n.Content[i]
		*budget -= 1 + len(key.Value)/64
		v, err := expand(n.Content[i+1], depth+1, budget)
		if err != nil {
			return nil, err
		}
		if key.ShortTag() == "!!merge" {
			if v.Kind == yaml.SequenceNode {
				merges = v.Content
			} else {
				merges = []*yaml.Node{v}
			}
			continue
		}
		k := *key
		k.Anchor, k.HeadComment, k.LineComment, k.FootComment = "", "", "", ""
		explicit[k.Value] = true
		out.Content = append(out.Content, &k, v)
	}
	for _, m := range merges {
		if m.Kind != yaml.MappingNode {
			return nil, errors.New("YAML 合并引用必须指向映射")
		}
		for i := 0; i < len(m.Content); i += 2 {
			k := m.Content[i]
			if !explicit[k.Value] {
				explicit[k.Value] = true
				out.Content = append(out.Content, k, m.Content[i+1])
			}
		}
	}
	return &out, nil
}

// encode 统一输出配置，保留两个可复用分组定义的独立锚点。
func encode(root *yaml.Node) ([]byte, error) {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if enc.Encode(root) != nil || enc.Close() != nil {
		return nil, errors.New("生成 Mihomo 配置失败")
	}
	return b.Bytes(), nil
}
