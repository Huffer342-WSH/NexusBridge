package core

import (
	"context"
	"crypto/rand"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"nexusbridge/internal/mihomo"
)

// MihomoPlan 描述初始化、接管、模板更新、删除、退出或恢复操作。
// 迁移决定只适用于 takeover，删除仅接受一个现有 Provider 的完整名称。
type MihomoPlan struct {
	KeepStatic bool              `json:"keep_static,omitempty"`
	Action     string            `json:"action"`
	Source     string            `json:"source,omitempty"`
	Custom     string            `json:"custom,omitempty"`
	Name       string            `json:"name,omitempty"`
	Kinds      map[string]string `json:"kinds,omitempty"`
	Reset      []string          `json:"reset,omitempty"`
	Discard    []string          `json:"discard,omitempty"`
}

// MihomoPreview 是不含配置正文的单次确认凭证及其影响范围。
type MihomoPreview struct {
	mihomo.Preview
	InstanceID     string `json:"instance_id"`
	ConfigPath     string `json:"config_path"`
	Action         string `json:"action"`
	FileSHA256     string `json:"file_sha256"`
	TemplateSHA256 string `json:"template_sha256"`
	Token          string `json:"token,omitempty"`
}

type pendingMihomo struct {
	id, revision, action, fileHash, templateHash, resultHash string
	template                                                 mihomo.Template
	change                                                   mihomo.Change
	expires                                                  time.Time
}

// 短期内存凭证不写 SQLite 或磁盘。只保留脱敏模板和决定，确认时重新读取原文件。
var confirmations = struct {
	sync.Mutex
	items map[string]pendingMihomo
}{items: make(map[string]pendingMihomo)}

func remember(p pendingMihomo) string {
	confirmations.Lock()
	defer confirmations.Unlock()
	now := time.Now()
	oldest := ""
	for key, item := range confirmations.items {
		if !item.expires.After(now) || item.id == p.id {
			delete(confirmations.items, key)
			continue
		}
		if oldest == "" || item.expires.Before(confirmations.items[oldest].expires) {
			oldest = key
		}
	}
	if len(confirmations.items) >= 32 {
		delete(confirmations.items, oldest)
	}
	token := rand.Text()
	p.expires = now.Add(10 * time.Minute)
	confirmations.items[token] = p
	return token
}

func (a *App) snapshot(ctx context.Context, hash string) ([]byte, error) {
	if hash == "" {
		return nil, nil
	}
	var data string
	ok, err := a.store.LoadSetting(ctx, templateKey+hash, &data)
	if err != nil {
		return nil, err
	}
	if !ok || mihomo.Digest([]byte(data)) != hash {
		return nil, errors.New("模板快照丢失或摘要不一致")
	}
	return []byte(data), nil
}

func readBackup(path, hash string) ([]byte, error) {
	if path == "" && hash == "" {
		return nil, nil
	}
	data, err := mihomo.ReadFile(path)
	if err != nil || data == nil || mihomo.Digest(data) != hash {
		return nil, errors.New("备份不存在或已被修改")
	}
	return data, nil
}

func (a *App) prepareMihomo(ctx context.Context, s *mihomoRegistry, r *mihomoRecord, p pendingMihomo) (mihomo.Candidate, []byte, error) {
	var c mihomo.Candidate
	if r.Revision != p.revision || r.ID != p.id {
		return c, nil, errors.New("实例已变化，请重新预览")
	}
	if p.action != "exit" {
		if err := s.checkOwner(r); err != nil {
			return c, nil, err
		}
	}
	data, err := mihomo.ReadFile(r.ConfigPath)
	if err != nil {
		return c, nil, err
	}
	if mihomo.Digest(data) != p.fileHash {
		return c, nil, errors.New("文件已变化，请重新预览")
	}
	if r.Frozen && p.action != "rollback" && p.action != "exit" {
		return c, nil, errors.New("已冻结写入，请先回查或回滚")
	}
	switch p.action {
	case "initialize":
		if data != nil || r.Managed {
			return c, nil, errors.New("仅可初始化尚不存在的配置")
		}
	case "takeover":
		if data == nil {
			return c, nil, errors.New("文件不存在，请选择初始化")
		}
	case "exit":
		if !r.Managed && !r.Frozen {
			return c, nil, errors.New("实例尚未接管")
		}
		c.Data = data
		c.Preserved = []string{"file"}
		return c, data, nil
	case "template", "delete", "add", "edit", "restore", "rollback":
		if (!r.Managed && !r.Frozen) || r.FileSHA256 != p.fileHash {
			return c, nil, errors.New("配置只读或已被外部修改，请重新接管")
		}
		if p.action == "restore" || p.action == "rollback" {
			if p.action == "restore" {
				if r.OriginalPath == "" {
					return c, nil, errors.New("没有接管前的原始文件")
				}
				c.Data, err = readBackup(r.OriginalPath, r.OriginalSHA256)
			} else {
				if r.Previous == nil || r.Previous.FileSHA256 == "" {
					return c, nil, errors.New("没有可回滚的版本")
				}
				c.Data, err = readBackup(r.BackupPath, r.Previous.FileSHA256)
			}
			if err != nil {
				return c, nil, err
			}
			inv, e := mihomo.Inspect(c.Data)
			if e != nil {
				return c, nil, e
			}
			c.Providers = inv.Providers
			c.Replaced = []string{"file"}
			c.Changed = mihomo.Diff(r.Fields, c.Data)
			return c, data, nil
		}
	default:
		return c, nil, errors.New("未知管理操作")
	}
	if mihomo.Digest(p.template.Snapshot) != p.templateHash {
		return c, nil, errors.New("模板版本不一致")
	}
	previous, err := a.snapshot(ctx, r.TemplateSHA256)
	if err != nil {
		return c, nil, err
	}
	// 只在接管时确认保留静态节点，后续写入已核对整文件摘要。
	if r.Managed && p.action != "takeover" {
		p.change.KeepStatic = true
	}
	c, err = mihomo.Build(data, p.template, previous, p.change)
	return c, data, err
}

// PreviewMihomo 为 initialize、takeover、template、delete、restore、rollback、exit 生成预览。
// 模板来源可选 builtin、github、custom，后者使用 Custom 中的 YAML 文本。
func (a *App) PreviewMihomo(ctx context.Context, id string, plan MihomoPlan) (MihomoPreview, error) {
	a.mihomoMu.Lock()
	defer a.mihomoMu.Unlock()
	var out MihomoPreview
	s, err := a.registry(ctx)
	if err != nil {
		return out, err
	}
	r, err := s.get(id)
	if err != nil {
		return out, err
	}
	if r.ConfigPath == "" {
		return out, errors.New("仅有控制器时为只读，请挂载启动文件的父目录")
	}
	data, err := mihomo.ReadFile(r.ConfigPath)
	if err != nil {
		return out, err
	}
	p := pendingMihomo{id: id, revision: r.Revision, action: plan.Action, fileHash: mihomo.Digest(data), templateHash: r.TemplateSHA256}
	switch plan.Action {
	case "initialize", "takeover", "template":
		if plan.Action == "takeover" {
			p.change = mihomo.Change{KeepStatic: plan.KeepStatic, Kinds: maps.Clone(plan.Kinds), Reset: slices.Clone(plan.Reset), Discard: slices.Clone(plan.Discard)}
		}
		p.template, err = mihomo.LoadTemplate(ctx, plan.Source, []byte(plan.Custom), &a.httpTransport)
		p.templateHash = mihomo.Digest(p.template.Snapshot)
	case "delete":
		p.change = mihomo.Change{Operation: "delete", Name: plan.Name}
		p.template.Snapshot, err = a.snapshot(ctx, r.TemplateSHA256)
	case "restore", "exit":
		p.templateHash = ""
	case "rollback":
		if r.Previous != nil {
			p.templateHash = r.Previous.TemplateSHA256
		}
	default:
		return out, errors.New("未知预览操作")
	}
	if err != nil {
		return out, err
	}
	c, _, err := a.prepareMihomo(ctx, s, r, p)
	if err != nil {
		return out, err
	}
	out = MihomoPreview{Preview: c.Preview, InstanceID: id, ConfigPath: r.ConfigPath, Action: p.action, FileSHA256: p.fileHash, TemplateSHA256: p.templateHash}
	if len(c.Issues) == 0 {
		p.resultHash = mihomo.Digest(c.Data)
		out.Token = remember(p)
	}
	return out, nil
}

// CancelMihomoPreview 作废尚未使用的凭证，不触碰文件和持久设置。
func (a *App) CancelMihomoPreview(id, token string) {
	confirmations.Lock()
	defer confirmations.Unlock()
	if p, ok := confirmations.items[token]; ok && p.id == id {
		delete(confirmations.items, token)
	}
}

// ConfirmMihomo 一次性消费与实例、动作和双摘要绑定的令牌，不允许追加修改预览参数。
func (a *App) ConfirmMihomo(ctx context.Context, id, action, token string) (MihomoInstance, error) {
	a.mihomoMu.Lock()
	defer a.mihomoMu.Unlock()
	var zero MihomoInstance
	confirmations.Lock()
	p, ok := confirmations.items[token]
	delete(confirmations.items, token)
	confirmations.Unlock()
	if !ok || p.id != id || p.action != action || !time.Now().Before(p.expires) {
		return zero, errors.New("确认令牌无效，请重新预览")
	}
	s, err := a.registry(ctx)
	if err != nil {
		return zero, err
	}
	r, err := s.get(id)
	if err != nil {
		return zero, err
	}
	c, data, err := a.prepareMihomo(ctx, s, r, p)
	if err != nil {
		return zero, err
	}
	if len(c.Issues) > 0 || mihomo.Digest(c.Data) != p.resultHash {
		return zero, errors.New("候选配置已变化，请重新预览")
	}
	if action == "exit" {
		r.MihomoBinding = MihomoBinding{}
		r.Previous, r.Fields, r.BackupPath = nil, nil, ""
		r.State, r.Frozen, r.Revision = "unverified", false, rand.Text()
		return r.view(), a.saveRegistry(ctx, s)
	}
	err = a.applyMihomo(ctx, s, r, p, data, c.Data)
	return r.view(), err
}

// AddInstanceMihomoProvider 为已接管实例添加订阅。
func (a *App) AddInstanceMihomoProvider(ctx context.Context, id, name, kind, address string) error {
	return a.updateMihomoProvider(ctx, id, mihomo.Change{Operation: "add", Name: name, Kind: kind, URL: address})
}

// UpdateMihomoProviderURL 修改指定订阅的地址，留空保留原值。
func (a *App) UpdateMihomoProviderURL(ctx context.Context, id, name, address string) error {
	return a.updateMihomoProvider(ctx, id, mihomo.Change{Operation: "edit", Name: name, URL: address})
}

func (a *App) updateMihomoProvider(ctx context.Context, id string, ch mihomo.Change) error {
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
	return a.changeProvider(ctx, s, r, ch)
}

func (a *App) changeProvider(ctx context.Context, s *mihomoRegistry, r *mihomoRecord, ch mihomo.Change) error {
	snapshot, err := a.snapshot(ctx, r.TemplateSHA256)
	if err != nil {
		return err
	}
	p := pendingMihomo{id: r.ID, revision: r.Revision, action: ch.Operation, fileHash: r.FileSHA256, templateHash: r.TemplateSHA256, template: mihomo.Template{Snapshot: snapshot}, change: ch}
	c, data, err := a.prepareMihomo(ctx, s, r, p)
	if err != nil {
		return err
	}
	if len(c.Issues) > 0 {
		return errors.New("存在不兼容配置，请重新预览接管")
	}
	if mihomo.Digest(c.Data) == r.FileSHA256 {
		return nil
	}
	return a.applyMihomo(ctx, s, r, p, data, c.Data)
}
