// Package mihomo 提供 Mihomo 配置目录解析与 Provider 安全写入。
package mihomo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const configFilename = "config.yaml"

// Provider 描述可对外展示的 Provider 元数据。
type Provider struct {
	Name   string `json:"name"`
	HasURL bool   `json:"has_url"`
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
	settings, _, _, err := readConfig(configDir)
	return settings, err
}

func readConfig(configDir string) (Settings, *yaml.Node, []byte, error) {
	dir, defaultDir, err := resolveRequestedConfigDir(configDir)
	if err != nil {
		return Settings{}, nil, nil, err
	}
	settings := Settings{
		ConfigDir: dir, DefaultConfigDir: defaultDir, ConfigPath: filepath.Join(dir, configFilename),
		Providers: []Provider{},
	}
	if info, err := os.Stat(dir); err != nil {
		if errors.Is(err, os.ErrNotExist) && dir == defaultDir {
			return settings, nil, nil, nil
		}
		return Settings{}, nil, nil, fmt.Errorf("无法读取 Mihomo 目录：%w", err)
	} else if !info.IsDir() {
		return Settings{}, nil, nil, errors.New("请选择 Mihomo 配置目录")
	}
	data, err := os.ReadFile(settings.ConfigPath)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil, nil, nil
	}
	if err != nil {
		return Settings{}, nil, nil, fmt.Errorf("读取 Mihomo 配置失败：%w", err)
	}
	root, err := parseConfig(data)
	if err != nil {
		return Settings{}, nil, nil, err
	}
	providers, err := providerMap(root)
	if err != nil {
		return Settings{}, nil, nil, err
	}
	settings.ConfigExists = true
	settings.Providers, err = listProviders(providers)
	return settings, root, data, err
}

// AddProvider 校验订阅后追加到配置，仅在明确选用模板时更新分流配置。
func AddProvider(ctx context.Context, request AddProviderRequest) (Settings, error) {
	return AddProviderWithTransport(ctx, request, nil)
}

// AddProviderWithTransport 通过当前应用的网络设置读取发布版模板。
func AddProviderWithTransport(ctx context.Context, request AddProviderRequest, transport http.RoundTripper) (Settings, error) {
	name := strings.TrimSpace(request.Name)
	if name == "" || strings.ContainsAny(name, "]\r\n") {
		return Settings{}, errors.New("Provider 名称不能为空或包含 ] 和换行符")
	}
	providerURL := strings.TrimSpace(request.URL)
	parsedURL, err := url.ParseRequestURI(providerURL)
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Hostname() == "" {
		return Settings{}, errors.New("请输入有效的 HTTP 或 HTTPS 订阅地址")
	}
	label := map[string]string{"monthly": "按月", "quota": "定量"}[request.Kind]
	if label == "" && request.Kind != "" {
		return Settings{}, errors.New("订阅类型必须为按月或定量")
	}
	// 兼容只传名称和 URL 的旧客户端。
	key := name
	if label != "" {
		key = label + "・" + name
	} else {
		label = "按月"
	}

	settings, root, original, err := readConfig(request.ConfigDir)
	if err != nil {
		return Settings{}, err
	}
	if !settings.ConfigExists && !request.ApplyTemplate {
		return Settings{}, errors.New("首次创建配置需要选用模板")
	}
	for _, entry := range settings.Providers {
		if entry.Name == key {
			return Settings{}, errors.New("该 Provider 已存在，请使用其他名称")
		}
	}

	template, err := readTemplate(ctx, request.TemplateSource, transport)
	if err != nil {
		return Settings{}, err
	}
	provider, err := templateProvider(template, label, name, providerURL)
	if err != nil {
		return Settings{}, err
	}
	if request.ApplyTemplate {
		root = applyRoutingTemplate(root, template)
	}
	providers, err := providerMap(root)
	if err != nil {
		return Settings{}, err
	}
	providers.Content = append(providers.Content, stringNode(key), provider)
	settings.Providers, err = listProviders(providers)
	if err != nil {
		return Settings{}, err
	}
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	if !settings.ConfigExists {
		if err := os.MkdirAll(settings.ConfigDir, 0700); err != nil {
			return Settings{}, err
		}
	}
	settings.BackupPath, err = writeDocument(settings.ConfigPath, root, original, request.ApplyTemplate)
	if err != nil {
		return Settings{}, err
	}
	settings.ConfigExists = true
	return settings, nil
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
	return doc.Content[0], nil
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
		provider := node.Content[i+1]
		if provider.Kind != yaml.MappingNode {
			return nil, errors.New("Mihomo Provider 必须是 YAML 映射")
		}
		address := field(provider, "url")
		result = append(result, Provider{Name: node.Content[i].Value, HasURL: address != nil && strings.TrimSpace(address.Value) != ""})
	}
	return result, nil
}
