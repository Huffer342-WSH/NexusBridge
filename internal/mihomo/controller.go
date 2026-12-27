package mihomo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Controller 仅访问显式绑定的控制器，不使用应用代理或环境代理。
type Controller struct {
	base   string
	secret string
	client http.Client
}

// 控制器错误按可恢复方式分类，不拼接响应正文和带凭据的请求。
var (
	ErrAuth        = errors.New("控制器需要认证")
	ErrTimeout     = errors.New("控制器请求超时，需回查运行状态")
	ErrReload      = errors.New("控制器拒绝重载")
	ErrMismatch    = errors.New("运行中的订阅或代理组与配置不一致")
	ErrNoNodes     = errors.New("订阅未返回节点，请检查订阅源后重试或撤销")
	ErrUnavailable = errors.New("控制器不可用或响应无效")
)

// ProbeResult 表示已验证的控制器、待认证目标或错误端口提示。
type ProbeResult struct {
	Address string `json:"address"`
	Status  string `json:"status"`
	Version string `json:"version,omitempty"`
}

// ControllerAddress 规范化 HTTP(S) 控制器地址，必须显式指定端口。
func ControllerAddress(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Hostname() == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("请输入控制器主机和端口")
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port == 0 {
		return "", errors.New("控制器端口无效")
	}
	return u.Scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), strconv.Itoa(int(port))), nil
}

// DetectAddress 只选择一个目标，明确指定优先，其次是文件中的控制器和本机默认端口。
func DetectAddress(explicit string, data []byte) (string, error) {
	if explicit != "" {
		return ControllerAddress(explicit)
	}
	if data != nil {
		root, err := parseConfig(data)
		if err != nil {
			return "", err
		}
		if address := value(root, "external-controller"); address != "" {
			if host, port, e := net.SplitHostPort(address); e == nil && (host == "" || host == "0.0.0.0" || host == "::" || host == "*") {
				address = net.JoinHostPort("127.0.0.1", port)
			}
			return ControllerAddress(address)
		}
		if value(root, "mixed-port") == "7890" || value(root, "port") == "7890" {
			return "http://127.0.0.1:7890", nil
		}
	}
	return "http://127.0.0.1:9090", nil
}

// NewController 创建仅限固定地址、校验证书且不跟随重定向的客户端。
func NewController(address, secret string) (*Controller, error) {
	base, err := ControllerAddress(address)
	if err != nil {
		return nil, err
	}
	return &Controller{base: base, secret: secret, client: http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true},
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (c *Controller) request(ctx context.Context, method, path string, body []byte, out any) error {
	if strings.HasSuffix(c.base, ":7890") {
		return errors.New("7890 是代理端口，请配置控制器端口")
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return ErrUnavailable
	}
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return ErrTimeout
		}
		return ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrAuth
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if path == "/configs?force=true" {
			return ErrReload
		}
		if resp.StatusCode == 503 && method == "PUT" {
			return ErrNoNodes
		}
		return fmt.Errorf("控制器返回 HTTP %d", resp.StatusCode)
	}
	if out != nil {
		const limit = 16 << 20
		b, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if e != nil || len(b) > limit || json.Unmarshal(b, out) != nil {
			return ErrUnavailable
		}
	}
	return nil
}

// Probe 使用版本和配置响应共同确认身份，401 只表示待认证。
func (c *Controller) Probe(ctx context.Context) (ProbeResult, error) {
	r := ProbeResult{Address: c.base, Status: "unavailable"}
	if strings.HasSuffix(c.base, ":7890") {
		r.Status = "configure_controller"
		return r, nil
	}
	var v struct {
		Version string `json:"version"`
	}
	var cfg struct {
		Mode      string  `json:"mode"`
		MixedPort *uint16 `json:"mixed-port"`
		Port      *uint16 `json:"port"`
	}
	err := c.request(ctx, "GET", "/version", nil, &v)
	if err == nil {
		if !validName(v.Version) || len(v.Version) > 100 {
			return r, ErrUnavailable
		}
		err = c.request(ctx, "GET", "/configs", nil, &cfg)
	}
	if errors.Is(err, ErrAuth) {
		r.Status = "auth_required"
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if cfg.Mode == "" && cfg.MixedPort == nil && cfg.Port == nil {
		return r, ErrUnavailable
	}
	r.Status, r.Version = "connected", v.Version
	return r, nil
}

// Providers 返回真实订阅的节点数和更新时间，忽略内核生成的 Compatible 集合。
func (c *Controller) Providers(ctx context.Context) (map[string]Provider, error) {
	var response struct {
		Providers map[string]struct {
			Vehicle   string            `json:"vehicleType"`
			Proxies   []json.RawMessage `json:"proxies"`
			UpdatedAt string            `json:"updatedAt"`
		} `json:"providers"`
	}
	if err := c.request(ctx, "GET", "/providers/proxies", nil, &response); err != nil {
		return nil, err
	}
	if response.Providers == nil {
		return nil, ErrUnavailable
	}
	result := map[string]Provider{}
	for key, p := range response.Providers {
		if strings.EqualFold(p.Vehicle, "Compatible") || !validName(key) {
			continue
		}
		typ := safeType(strings.ToLower(p.Vehicle))
		kind, _ := identity(key, nil)
		updated := ""
		if _, err := time.Parse(time.RFC3339Nano, p.UpdatedAt); err == nil {
			updated = p.UpdatedAt
		}
		result[key] = Provider{Name: key, Type: typ, Kind: kind, HasURL: typ == "http", Nodes: len(p.Proxies), UpdatedAt: updated}
	}
	return result, nil
}

// Refresh 只刷新一个订阅，随后回查其节点数。
func (c *Controller) Refresh(ctx context.Context, name string) (Provider, error) {
	if !validName(name) || name == "." || name == ".." {
		return Provider{}, errors.New("订阅名称无效")
	}
	if err := c.request(ctx, "PUT", "/providers/proxies/"+url.PathEscape(name), nil, nil); err != nil {
		return Provider{}, err
	}
	providers, err := c.Providers(ctx)
	if err != nil {
		return Provider{}, err
	}
	p, ok := providers[name]
	if !ok {
		return Provider{}, ErrMismatch
	}
	if p.Nodes == 0 {
		return p, ErrNoNodes
	}
	return p, nil
}

// Reload 要求对端从自己的启动路径加载，不发送本地配置或订阅内容。
func (c *Controller) Reload(ctx context.Context, peerPath string) error {
	if strings.TrimSpace(peerPath) == "" {
		return errors.New("请指定对端启动文件路径")
	}
	body, _ := json.Marshal(map[string]string{"path": peerPath})
	return c.request(ctx, "PUT", "/configs?force=true", body, nil)
}

// Verify 回查全部订阅和预期分组，独立报告空订阅。
func (c *Controller) Verify(ctx context.Context, want Inventory) error {
	providers, err := c.Providers(ctx)
	if err != nil {
		return err
	}
	if len(providers) != len(want.Providers) {
		return ErrMismatch
	}
	empty := false
	for _, p := range want.Providers {
		got, ok := providers[p.Name]
		if !ok {
			return ErrMismatch
		}
		if got.Nodes == 0 {
			empty = true
		}
	}
	var resp struct {
		Proxies map[string]json.RawMessage `json:"proxies"`
	}
	if err = c.request(ctx, "GET", "/proxies", nil, &resp); err != nil {
		return err
	}
	if resp.Proxies == nil {
		return ErrUnavailable
	}
	for _, name := range want.Groups {
		if _, ok := resp.Proxies[name]; !ok {
			return ErrMismatch
		}
	}
	if empty {
		return ErrNoNodes
	}
	return nil
}
