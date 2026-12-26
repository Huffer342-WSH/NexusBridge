// Package network 管理 NexusBridge 的出站 HTTP 代理与直连规则。
package network

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"

	"golang.org/x/net/http/httpproxy"
)

const (
	// ProxyModeSystem 使用进程继承的系统代理。
	ProxyModeSystem = "system"
	// ProxyModeManual 对 HTTP 和 HTTPS 使用指定代理。
	ProxyModeManual = "manual"
	// ProxyModeDirect 对全部地址使用直连。
	ProxyModeDirect = "direct"
	// DefaultNoProxy 是网络设置页面可恢复的默认直连规则，一行一项。
	DefaultNoProxy = `localhost
127.*
192.168.*
10.*
172.16.*
172.17.*
172.18.*
172.19.*
172.20.*
172.21.*
172.22.*
172.23.*
172.24.*
172.25.*
172.26.*
172.27.*
172.28.*
172.29.*
172.30.*
172.31.*
dl.steam.clngaa.com
st.dl.eccdnx.com
*.bilibili.com
*.bilivideo.com
*yuanshen.com
ug.local`
)

// NormalizeProxyMode 返回规范化后的代理模式，空值兼容为系统代理。
func NormalizeProxyMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", ProxyModeSystem:
		return ProxyModeSystem
	case ProxyModeManual:
		return ProxyModeManual
	case ProxyModeDirect:
		return ProxyModeDirect
	default:
		return strings.ToLower(strings.TrimSpace(mode))
	}
}

// ParseManualProxyURL 解析手动代理地址并补全省略的 http 协议。
func ParseManualProxyURL(rawURL string) (*url.URL, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, fmt.Errorf("network.proxy_url is required when network.mode is manual")
	}
	if !strings.Contains(rawURL, "://") {
		rawURL = "http://" + rawURL
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		if err != nil {
			return nil, fmt.Errorf("network.proxy_url is invalid: %w", err)
		}
		return nil, fmt.Errorf("network.proxy_url must include host")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "socks5":
		return parsed, nil
	default:
		return nil, fmt.Errorf("network.proxy_url scheme must be http, https, or socks5")
	}
}

// ValidateProxyConfig 验证代理模式和手动代理地址。
func ValidateProxyConfig(mode, proxyURL string) error {
	switch NormalizeProxyMode(mode) {
	case ProxyModeSystem, ProxyModeDirect:
		return nil
	case ProxyModeManual:
		_, err := ParseManualProxyURL(proxyURL)
		return err
	default:
		return fmt.Errorf("network.mode must be system, manual, or direct")
	}
}

// NormalizeNoProxyLines 将分号、逗号或换行分隔的规则规范为一行一项。
func NormalizeNoProxyLines(value string) string {
	seen := map[string]struct{}{}
	lines := make([]string, 0)
	for _, item := range strings.FieldsFunc(value, func(r rune) bool {
		return r == ';' || r == ',' || r == '\r' || r == '\n'
	}) {
		item = strings.TrimSpace(item)
		key := strings.ToLower(item)
		if item == "" {
			continue
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		lines = append(lines, item)
	}
	return strings.Join(lines, "\n")
}

// Transport 为同一应用内的所有请求共享连接池，切换代理时不中断已发出的请求。
type Transport struct {
	current atomic.Pointer[http.Transport]
}

// NewHTTPTransport 按本次设置构造独立的代理选择器，避免标准库缓存首次请求的环境变量。
func NewHTTPTransport(mode, proxyURL, noProxy, qbURL string) (*http.Transport, error) {
	cfg := httpproxy.FromEnvironment()
	switch NormalizeProxyMode(mode) {
	case ProxyModeSystem:
	case ProxyModeManual:
		proxy, err := ParseManualProxyURL(proxyURL)
		if err != nil {
			return nil, err
		}
		cfg.HTTPProxy, cfg.HTTPSProxy = proxy.String(), proxy.String()
	case ProxyModeDirect:
		cfg.HTTPProxy, cfg.HTTPSProxy = "", ""
	default:
		return nil, fmt.Errorf("network.mode must be system, manual or direct")
	}
	cfg.NoProxy = EnvironmentNoProxy(noProxy, qbURL)
	resolve := cfg.ProxyFunc()
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, fmt.Errorf("unexpected default HTTP transport %T", http.DefaultTransport)
	}
	transport := base.Clone()
	transport.Proxy = func(req *http.Request) (*url.URL, error) { return resolve(req.URL) }
	return transport, nil
}

// Replace 让新请求立即采用新连接池，并释放旧池中的空闲连接。
func (t *Transport) Replace(next *http.Transport) {
	if previous := t.current.Swap(next); previous != nil {
		previous.CloseIdleConnections()
	}
}

// RoundTrip 按发出请求时生效的网络设置发送请求。
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.current.Load().RoundTrip(req)
}

// CloseIdleConnections 释放当前连接池中的空闲连接。
func (t *Transport) CloseIdleConnections() {
	if active := t.current.Load(); active != nil {
		active.CloseIdleConnections()
	}
}

// EnvironmentNoProxy 将页面规则转换为 Go 标准库可识别的 NO_PROXY 值。
func EnvironmentNoProxy(noProxy, qbURL string) string {
	values := strings.Split(NormalizeNoProxyLines(noProxy), "\n")
	seen := map[string]struct{}{}
	result := make([]string, 0, len(values)+2)
	appendValue := func(value string) {
		for _, normalized := range normalizeNoProxyValue(value) {
			key := strings.ToLower(normalized)
			if normalized == "" {
				continue
			}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			result = append(result, normalized)
		}
	}
	for _, value := range values {
		appendValue(value)
	}
	if qbURL != "" {
		if !strings.Contains(qbURL, "://") {
			qbURL = "http://" + qbURL
		}
		if parsed, err := url.Parse(qbURL); err == nil {
			appendValue(parsed.Hostname())
		}
	}
	return strings.Join(result, ",")
}

// normalizeNoProxyValue 将界面中的通配符转换为 NO_PROXY 支持的 CIDR 或域名规则。
func normalizeNoProxyValue(value string) []string {
	value = strings.TrimSpace(value)
	if value == "*" {
		return []string{"*"}
	}
	if cidr := wildcardIPv4CIDR(value); cidr != "" {
		return []string{cidr}
	}
	if strings.HasPrefix(value, "*.") {
		domain := strings.TrimPrefix(value, "*.")
		return []string{domain, "." + domain}
	}
	if strings.HasPrefix(value, "*") {
		domain := strings.TrimPrefix(value, "*")
		domain = strings.TrimPrefix(domain, ".")
		return []string{domain, "." + domain}
	}
	return []string{value}
}

// wildcardIPv4CIDR 将 127.* 和 192.168.* 一类规则转换为 CIDR。
func wildcardIPv4CIDR(value string) string {
	parts := strings.Split(value, ".")
	if len(parts) < 2 || len(parts) > 4 {
		return ""
	}
	fixed := 0
	for _, part := range parts {
		if part == "*" {
			break
		}
		for _, char := range part {
			if char < '0' || char > '9' {
				return ""
			}
		}
		fixed++
	}
	if fixed == len(parts) || parts[fixed] != "*" {
		return ""
	}
	for _, part := range parts[fixed:] {
		if part != "*" {
			return ""
		}
	}
	octets := make([]string, 4)
	for index := range octets {
		if index < fixed {
			octets[index] = parts[index]
		} else {
			octets[index] = "0"
		}
	}
	return strings.Join(octets, ".") + fmt.Sprintf("/%d", fixed*8)
}
