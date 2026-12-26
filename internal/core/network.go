package core

import (
	"context"
	"strings"

	"nexusbridge/internal/config"
	"nexusbridge/internal/network"
	"nexusbridge/internal/storage"
)

// GetNetworkConfig 读取当前生效的网络代理设置。
func (a *App) GetNetworkConfig(ctx context.Context) config.NetworkConfig {
	return a.effectiveNetworkConfig(ctx)
}

// SaveNetworkConfig 保存网络代理设置。
func (a *App) SaveNetworkConfig(ctx context.Context, cfg config.NetworkConfig) (config.NetworkConfig, error) {
	cfg.Mode = network.NormalizeProxyMode(cfg.Mode)
	cfg.ProxyURL = strings.TrimSpace(cfg.ProxyURL)
	cfg.NoProxy = network.NormalizeNoProxyLines(cfg.NoProxy)
	if cfg.NoProxy == "" {
		cfg.NoProxy = network.DefaultNoProxy
	}
	a.networkMu.Lock()
	defer a.networkMu.Unlock()
	transport, err := network.NewHTTPTransport(cfg.Mode, cfg.ProxyURL, cfg.NoProxy, a.effectiveQBConfig(ctx).URL)
	if err != nil {
		return config.NetworkConfig{}, err
	}
	if err := a.store.SaveSetting(ctx, storage.NetworkSettingKey, cfg); err != nil {
		return config.NetworkConfig{}, err
	}
	a.httpTransport.Replace(transport)
	a.coverCache.RetryFailures()
	return cfg, nil
}

// applyNetworkConfig 在启动或 qB 地址变更后重新计算代理及直连规则。
func (a *App) applyNetworkConfig(ctx context.Context) error {
	a.networkMu.Lock()
	defer a.networkMu.Unlock()
	cfg := a.effectiveNetworkConfig(ctx)
	transport, err := network.NewHTTPTransport(cfg.Mode, cfg.ProxyURL, cfg.NoProxy, a.effectiveQBConfig(ctx).URL)
	if err != nil {
		return err
	}
	a.httpTransport.Replace(transport)
	return nil
}

// effectiveNetworkConfig 合并配置文件和数据库中的网络代理设置。
func (a *App) effectiveNetworkConfig(ctx context.Context) config.NetworkConfig {
	cfg := a.cfg.Network
	var stored config.NetworkConfig
	if ok, err := a.store.LoadSetting(ctx, storage.NetworkSettingKey, &stored); err == nil && ok {
		cfg = stored
	}
	cfg.Mode = network.NormalizeProxyMode(cfg.Mode)
	cfg.ProxyURL = strings.TrimSpace(cfg.ProxyURL)
	cfg.NoProxy = network.NormalizeNoProxyLines(cfg.NoProxy)
	if cfg.NoProxy == "" {
		cfg.NoProxy = network.DefaultNoProxy
	}
	return cfg
}
