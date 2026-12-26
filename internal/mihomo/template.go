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

// readTemplate 只有手动选择发布版时才访问固定地址，下载请求不携带订阅参数。
func readTemplate(ctx context.Context, source string, transport http.RoundTripper) (*yaml.Node, error) {
	data := builtinTemplate
	switch source {
	case "", "builtin":
	case "github":
		client := http.Client{
			Transport:     transport,
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, publishedTemplateURL, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, errors.New("无法获取 GitHub 模板，请检查网络或选择内置模板")
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("GitHub 模板下载失败（HTTP %d）", resp.StatusCode)
		}
		const maxBytes = 512 << 10
		data, err = io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		if err != nil || len(data) > maxBytes {
			return nil, errors.New("GitHub 模板读取失败或超过 512 KiB")
		}
	default:
		return nil, errors.New("不支持的模板来源")
	}
	root, err := parseConfig(data)
	if err != nil {
		return nil, fmt.Errorf("模板不可用：%w", err)
	}
	for key, kind := range map[string]yaml.Kind{
		"proxy-providers": yaml.MappingNode, "proxy-groups": yaml.SequenceNode,
		"rule-providers": yaml.MappingNode, "rules": yaml.SequenceNode, "dns": yaml.MappingNode,
	} {
		if node := field(root, key); node == nil || node.Kind != kind || len(node.Content) == 0 {
			return nil, fmt.Errorf("模板中缺少有效的 %s", key)
		}
	}
	return root, nil
}

// templateProvider 取与计费类型对应的样例，保留健康检查、过滤器及国旗重命名规则。
func templateProvider(template *yaml.Node, label, name, address string) (*yaml.Node, error) {
	examples := field(template, "proxy-providers")
	for i := 1; i < len(examples.Content); i += 2 {
		provider := examples.Content[i]
		override := field(provider, "override")
		prefix := field(override, "additional-prefix")
		if prefix == nil || !strings.HasPrefix(prefix.Value, "["+label+"・") {
			continue
		}
		kind, url := field(provider, "type"), field(provider, "url")
		if kind == nil || kind.Value != "http" || url == nil || url.Kind != yaml.ScalarNode {
			return nil, errors.New("模板中的 HTTP Provider 样例无效")
		}
		*url = *stringNode(address)
		*prefix = *stringNode("[" + label + "・" + name + "] ")
		// 单独导入定量订阅时，其国旗规则可能引用了将被丢弃的按月样例。
		if renames := field(override, "proxy-name"); renames != nil {
			if renames.Kind == yaml.AliasNode {
				*renames = *renames.Alias
			}
			renames.Anchor = ""
			renames.HeadComment = ""
		}
		// 由 Mihomo 根据 URL 分配缓存路径，避免多个订阅写入同一个文件。
		for j := 0; j < len(provider.Content); j += 2 {
			if provider.Content[j].Value == "path" {
				provider.Content = append(provider.Content[:j], provider.Content[j+2:]...)
				break
			}
		}
		return provider, nil
	}
	return nil, fmt.Errorf("模板缺少%s订阅样例", label)
}

// applyRoutingTemplate 仅导入分流相关字段，保留本地端口、控制器、认证和全部已有 Provider。
func applyRoutingTemplate(current, template *yaml.Node) *yaml.Node {
	managed := map[string]bool{
		"x-select": true, "x-auto": true, "proxy-groups": true,
		"rule-providers": true, "rules": true, "dns": true,
	}
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if current != nil {
		for i := 0; i < len(current.Content); i += 2 {
			if !managed[current.Content[i].Value] {
				root.Content = append(root.Content, current.Content[i:i+2]...)
			}
		}
	} else {
		// 新建的本机配置默认不开放局域网访问。
		root.Content = append(root.Content, stringNode("allow-lan"), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"})
		for _, key := range []string{"mixed-port", "mode", "log-level", "tcp-concurrent", "geodata-mode", "sniffer", "find-process-mode"} {
			if node := field(template, key); node != nil {
				root.Content = append(root.Content, stringNode(key), node)
			}
		}
	}
	// 按原顺序保留分组锚点与后续引用。示例订阅永远不写入配置。
	for i := 0; i < len(template.Content); i += 2 {
		if managed[template.Content[i].Value] {
			root.Content = append(root.Content, template.Content[i:i+2]...)
		}
	}
	return root
}
