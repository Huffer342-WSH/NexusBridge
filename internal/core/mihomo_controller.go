package core

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sort"

	"nexusbridge/internal/mihomo"
)

// ProbeMihomo 仅向已绑定地址发送已有密钥，临时输入或文件推断出的其他地址始终匿名探测。
func (a *App) ProbeMihomo(ctx context.Context, id, explicit string) (mihomo.ProbeResult, error) {
	a.mihomoMu.Lock()
	defer a.mihomoMu.Unlock()
	var zero mihomo.ProbeResult
	var bound, secret string
	var data []byte
	if id != "" {
		s, err := a.registry(ctx)
		if err != nil {
			return zero, err
		}
		r, err := s.get(id)
		if err != nil {
			return zero, err
		}
		bound = r.Controller
		if explicit == "" {
			explicit = bound
		}
		if explicit == "" && r.ConfigPath != "" {
			data, err = mihomo.ReadFile(r.ConfigPath)
			if err != nil {
				return zero, err
			}
		}
		if bound != "" && explicit == bound {
			secret = r.Secret
		}
	}
	addr, err := mihomo.DetectAddress(explicit, data)
	if err != nil {
		return zero, err
	}
	client, err := mihomo.NewController(addr, secret)
	if err != nil {
		return zero, err
	}
	return client.Probe(ctx)
}

// AuthorizeMihomo 对用户确认的已绑定地址验证新密钥，拒绝把授权交给并发变更后的目标。
func (a *App) AuthorizeMihomo(ctx context.Context, id, address, secret string) error {
	a.mihomoMu.Lock()
	defer a.mihomoMu.Unlock()
	s, err := a.registry(ctx)
	if err != nil {
		return err
	}
	r, err := s.get(id)
	if err != nil {
		return err
	}
	addr, err := mihomo.ControllerAddress(address)
	if err != nil || addr != r.Controller {
		return errors.New("控制器目标已变化，请重新确认地址")
	}
	if secret != "" {
		client, e := mihomo.NewController(addr, secret)
		if e != nil {
			return e
		}
		result, e := client.Probe(ctx)
		if e != nil {
			return e
		}
		if result.Status != "connected" {
			return mihomo.ErrAuth
		}
	}
	r.Secret, r.Revision = secret, rand.Text()
	return a.saveRegistry(ctx, s)
}

// MihomoDetail 分别报告文件状态与实时探测结果。运行数据缺失时保留本地列表。
type MihomoDetail struct {
	Instance        MihomoInstance         `json:"instance"`
	ConfigExists    bool                   `json:"config_exists"`
	ConfigError     string                 `json:"config_error,omitempty"`
	Controller      mihomo.ProbeResult     `json:"controller"`
	ControllerError string                 `json:"controller_error,omitempty"`
	Providers       []MihomoProviderStatus `json:"providers"`
}

// MihomoProviderStatus 区分运行时返回零节点与尚未获取统计。
type MihomoProviderStatus struct {
	mihomo.Provider
	Live bool `json:"live"`
}

// GetMihomoInstance 在同一实例快照上合并本地订阅与控制器统计。
func (a *App) GetMihomoInstance(ctx context.Context, id string) (MihomoDetail, error) {
	a.mihomoMu.Lock()
	defer a.mihomoMu.Unlock()
	var out MihomoDetail
	s, err := a.registry(ctx)
	if err != nil {
		return out, err
	}
	r, err := s.get(id)
	if err != nil {
		return out, err
	}
	out.Controller.Status = "disconnected"
	out.Providers = []MihomoProviderStatus{}
	var data []byte
	if r.ConfigPath != "" {
		data, err = mihomo.ReadFile(r.ConfigPath)
	}
	out.Instance = r.fileView(data, err)
	out.ConfigExists = data != nil
	if err == nil {
		var inv mihomo.Inventory
		inv, err = mihomo.Inspect(data)
		for _, p := range inv.Providers {
			out.Providers = append(out.Providers, MihomoProviderStatus{Provider: p})
		}
	}
	if err != nil {
		out.ConfigError = err.Error()
	}
	if r.Controller == "" {
		return out, nil
	}
	client, err := mihomo.NewController(r.Controller, r.Secret)
	if err != nil {
		return out, err
	}
	out.Controller, err = client.Probe(ctx)
	if err != nil {
		out.ControllerError = err.Error()
		return out, nil
	}
	if out.Controller.Status != "connected" {
		return out, nil
	}
	live, err := client.Providers(ctx)
	if err != nil {
		out.ControllerError = err.Error()
		return out, nil
	}
	if !out.ConfigExists && out.ConfigError == "" {
		for _, p := range live {
			out.Providers = append(out.Providers, MihomoProviderStatus{Provider: p, Live: true})
		}
		sort.Slice(out.Providers, func(i, j int) bool { return out.Providers[i].Name < out.Providers[j].Name })
	} else {
		for i, p := range out.Providers {
			if v, ok := live[p.Name]; ok {
				out.Providers[i].Nodes, out.Providers[i].UpdatedAt, out.Providers[i].Live = v.Nodes, v.UpdatedAt, true
			}
		}
	}
	return out, nil
}

// ListMihomoProviders 兼容仅需订阅列表的调用方，控制器暂时离线时返回本地订阅。
func (a *App) ListMihomoProviders(ctx context.Context, id string) ([]mihomo.Provider, error) {
	d, err := a.GetMihomoInstance(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.ConfigError != "" {
		return nil, errors.New(d.ConfigError)
	}
	list := make([]mihomo.Provider, len(d.Providers))
	for i, p := range d.Providers {
		list[i] = p.Provider
	}
	return list, nil
}

// RefreshMihomoProvider 仅允许刷新已接管文件中存在的一条订阅。
func (a *App) RefreshMihomoProvider(ctx context.Context, id, name string) (mihomo.Provider, error) {
	a.mihomoMu.Lock()
	defer a.mihomoMu.Unlock()
	var zero mihomo.Provider
	s, err := a.registry(ctx)
	if err != nil {
		return zero, err
	}
	r, err := s.get(id)
	if err != nil {
		return zero, err
	}
	if !r.Managed || r.Frozen || r.Controller == "" {
		return zero, errors.New("实例只读、已冻结或没有控制器")
	}
	if err = s.checkOwner(r); err != nil {
		return zero, err
	}
	data, err := mihomo.ReadFile(r.ConfigPath)
	if err != nil {
		return zero, err
	}
	if mihomo.Digest(data) != r.FileSHA256 {
		return zero, errors.New("配置已被外部修改")
	}
	inv, err := mihomo.Inspect(data)
	if err != nil {
		return zero, err
	}
	if !slices.ContainsFunc(inv.Providers, func(p mihomo.Provider) bool { return p.Name == name }) {
		return zero, errors.New("订阅不存在")
	}
	client, err := mihomo.NewController(r.Controller, r.Secret)
	if err != nil {
		return zero, err
	}
	p, err := client.Refresh(ctx, name)
	if err == nil && r.State == "source_error" {
		if err = client.Verify(ctx, inv); err == nil {
			r.State = "running"
			err = a.saveRegistry(ctx, s)
		}
	}
	return p, err
}
