package core

import (
	"context"
	"crypto/rand"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"nexusbridge/internal/mihomo"
	"nexusbridge/internal/storage"
)

const templateKey = "mihomo.template."

// MihomoConnection 将浏览器面板、后端控制器、本地文件和对端路径分别绑定。
type MihomoConnection struct {
	Name       string `json:"name"`
	Controller string `json:"controller"`
	Panel      string `json:"panel"`
	ConfigPath string `json:"config_path"`
	ReloadPath string `json:"reload_path"`
}

// MihomoBinding 记录文件版本与管理归属，不保存订阅明文。
type MihomoBinding struct {
	Managed        bool   `json:"managed"`
	FileSHA256     string `json:"file_sha256,omitempty"`
	TemplateSHA256 string `json:"template_sha256,omitempty"`
	OriginalPath   string `json:"original_path,omitempty"`
	OriginalSHA256 string `json:"original_sha256,omitempty"`
}

// MihomoInstance 是实例对外视图，不含控制器密钥与配置正文。
type MihomoInstance struct {
	MihomoConnection
	MihomoBinding
	ID              string   `json:"id"`
	HasSecret       bool     `json:"has_secret"`
	State           string   `json:"state"`
	Frozen          bool     `json:"frozen"`
	BackupPath      string   `json:"backup_path,omitempty"`
	ExternalChanges []string `json:"external_changes,omitempty"`
	Hint            string   `json:"hint,omitempty"`
}

type mihomoRecord struct {
	MihomoInstance
	Secret   string            `json:"secret,omitempty"`
	Revision string            `json:"revision"`
	Fields   map[string]string `json:"fields,omitempty"`
	Previous *MihomoBinding    `json:"previous,omitempty"`
}
type mihomoRegistry struct {
	ConfigDir string          `json:"config_dir,omitempty"`
	Instances []*mihomoRecord `json:"instances"`
}

func canonicalPath(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	// 解析存在的父目录，允许在尚未建立的默认目录初始化。
	dir := filepath.Dir(abs)
	var missing []string
	for {
		real, e := filepath.EvalSymlinks(dir)
		if e == nil {
			for i := len(missing) - 1; i >= 0; i-- {
				real = filepath.Join(real, missing[i])
			}
			return filepath.Join(real, filepath.Base(abs)), nil
		}
		if !errors.Is(e, os.ErrNotExist) || filepath.Dir(dir) == dir {
			return "", errors.New("无法解析配置目录")
		}
		missing = append(missing, filepath.Base(dir))
		dir = filepath.Dir(dir)
	}
}

func samePath(a, b string) bool {
	if a == b || (runtime.GOOS == "windows" && strings.EqualFold(a, b)) {
		return true
	}
	x, e := os.Stat(a)
	if e != nil {
		return false
	}
	y, e := os.Stat(b)
	return e == nil && os.SameFile(x, y)
}

func (s *mihomoRegistry) checkOwner(r *mihomoRecord) error {
	if r.ConfigPath == "" {
		return errors.New("仅有控制器时为只读，请挂载启动文件的父目录")
	}
	path, err := canonicalPath(r.ConfigPath)
	if err != nil || path != r.ConfigPath {
		return errors.New("配置路径已变化，请重新绑定")
	}
	for _, other := range s.Instances {
		if other.ID != r.ID && (other.Managed || other.Frozen) && samePath(other.ConfigPath, path) {
			return errors.New("该配置已由其他实例接管")
		}
		for _, p := range []string{other.OriginalPath, other.BackupPath} {
			if p != "" && samePath(p, path) {
				return errors.New("不能接管备份文件")
			}
		}
	}
	return nil
}

func (s *mihomoRegistry) get(id string) (*mihomoRecord, error) {
	for _, r := range s.Instances {
		if r.ID == id {
			return r, nil
		}
	}
	return nil, errors.New("未找到 Mihomo 实例")
}

func (s *mihomoRegistry) selectDir(dir string) error {
	path, err := canonicalPath(filepath.Join(dir, "config.yaml"))
	if err != nil {
		return err
	}
	s.ConfigDir = dir
	for _, r := range s.Instances {
		if samePath(path, r.ConfigPath) {
			return nil
		}
	}
	s.Instances = append(s.Instances, &mihomoRecord{MihomoInstance: MihomoInstance{
		ID: rand.Text(), State: "unverified", MihomoConnection: MihomoConnection{Name: filepath.Base(dir), ConfigPath: path},
	}, Revision: rand.Text()})
	return nil
}

func (a *App) registry(ctx context.Context) (*mihomoRegistry, error) {
	var s mihomoRegistry
	if _, err := a.store.LoadSetting(ctx, storage.MihomoSettingKey, &s); err != nil {
		return nil, err
	}
	if s.Instances == nil && s.ConfigDir != "" {
		if err := s.selectDir(s.ConfigDir); err != nil {
			return nil, err
		}
		if err := a.saveRegistry(ctx, &s); err != nil {
			return nil, err
		}
	}
	return &s, nil
}

func (a *App) saveRegistry(ctx context.Context, s *mihomoRegistry) error {
	return a.store.SaveSetting(ctx, storage.MihomoSettingKey, s)
}

func (r *mihomoRecord) view() MihomoInstance {
	if r.Managed || r.Frozen {
		return r.fileView(mihomo.ReadFile(r.ConfigPath))
	}
	return r.fileView(nil, nil)
}

// fileView 让详情中的变更摘要和订阅解析共用同一份文件内容。
func (r *mihomoRecord) fileView(data []byte, err error) MihomoInstance {
	v := r.MihomoInstance
	v.HasSecret = r.Secret != ""
	if v.ConfigPath == "" {
		v.Hint = "仅控制器连接为只读，请共享并挂载启动文件的父目录"
	}
	if v.Managed || v.Frozen {
		if err != nil {
			v.State = "unreadable"
		} else if mihomo.Digest(data) != v.FileSHA256 {
			v.State = "external_change"
			v.ExternalChanges = mihomo.Diff(r.Fields, data)
			if len(v.ExternalChanges) == 0 {
				v.ExternalChanges = []string{"file_bytes"}
			}
		}
	}
	return v
}

// ListMihomoInstances 返回各实例状态与脱敏的外部变动摘要。
func (a *App) ListMihomoInstances(ctx context.Context) ([]MihomoInstance, error) {
	a.mihomoMu.Lock()
	defer a.mihomoMu.Unlock()
	s, err := a.registry(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MihomoInstance, 0, len(s.Instances))
	for _, r := range s.Instances {
		out = append(out, r.view())
	}
	return out, nil
}

// SaveMihomoInstance 新建或更新实例。已接管文件须先退出管理才能重新绑定。
func (a *App) SaveMihomoInstance(ctx context.Context, id string, in MihomoConnection) (MihomoInstance, error) {
	a.mihomoMu.Lock()
	defer a.mihomoMu.Unlock()
	var zero MihomoInstance
	s, err := a.registry(ctx)
	if err != nil {
		return zero, err
	}
	if strings.TrimSpace(in.Name) == "" || (in.ConfigPath == "" && in.Controller == "") {
		return zero, errors.New("请提供名称和配置文件或控制器地址")
	}
	if in.Panel != "" {
		u, e := url.Parse(in.Panel)
		if e != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return zero, errors.New("请提供不含凭据的 HTTP(S) 面板地址")
		}
	}
	if in.Controller != "" {
		in.Controller, err = mihomo.ControllerAddress(in.Controller)
		if err != nil {
			return zero, err
		}
	}
	in.ConfigPath, err = canonicalPath(in.ConfigPath)
	if err != nil {
		return zero, err
	}
	var r *mihomoRecord
	if id == "" {
		r = &mihomoRecord{MihomoInstance: MihomoInstance{ID: rand.Text(), State: "unverified"}}
		s.Instances = append(s.Instances, r)
	} else {
		r, err = s.get(id)
		if err != nil {
			return zero, err
		}
		if (r.Managed || r.Frozen) && in.ConfigPath != r.ConfigPath {
			return zero, errors.New("请先退出当前文件管理")
		}
		if in.Controller != r.Controller {
			r.Secret = ""
		}
		if in.Controller != r.Controller || in.ReloadPath != r.ReloadPath {
			r.State = "unverified"
		}
	}
	r.MihomoConnection = in
	r.Revision = rand.Text()
	if err = a.saveRegistry(ctx, s); err != nil {
		return zero, err
	}
	return r.view(), nil
}

// DeleteMihomoInstance 仅移除连接记录，绝不删除文件或备份。
func (a *App) DeleteMihomoInstance(ctx context.Context, id string) error {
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
	if r.Managed || r.Frozen {
		return errors.New("请先退出管理")
	}
	s.Instances = slices.DeleteFunc(s.Instances, func(r *mihomoRecord) bool { return r.ID == id })
	if samePath(filepath.Join(s.ConfigDir, "config.yaml"), r.ConfigPath) {
		s.ConfigDir = ""
	}
	return a.saveRegistry(ctx, s)
}

// GetMihomoSettings 兼容旧目录读取入口。
func (a *App) GetMihomoSettings(ctx context.Context, dir string) (mihomo.Settings, error) {
	a.mihomoMu.Lock()
	defer a.mihomoMu.Unlock()
	s, err := a.registry(ctx)
	if err != nil {
		return mihomo.Settings{}, err
	}
	if strings.TrimSpace(dir) == "" {
		dir = s.ConfigDir
	}
	return mihomo.Load(dir)
}

// SaveMihomoConfigDir 将新选择的目录登记为只读实例，保留已有绑定。
func (a *App) SaveMihomoConfigDir(ctx context.Context, dir string) (mihomo.Settings, error) {
	a.mihomoMu.Lock()
	defer a.mihomoMu.Unlock()
	v, err := mihomo.Load(dir)
	if err != nil {
		return v, err
	}
	s, err := a.registry(ctx)
	if err != nil {
		return v, err
	}
	if err = s.selectDir(v.ConfigDir); err != nil {
		return v, err
	}
	return v, a.saveRegistry(ctx, s)
}

// AddMihomoProvider 兼容旧接口，仅允许对已接管文件使用绑定的快照追加。
func (a *App) AddMihomoProvider(ctx context.Context, req mihomo.AddProviderRequest) (mihomo.Settings, error) {
	a.mihomoMu.Lock()
	defer a.mihomoMu.Unlock()
	var zero mihomo.Settings
	s, err := a.registry(ctx)
	if err != nil {
		return zero, err
	}
	if strings.TrimSpace(req.ConfigDir) == "" {
		req.ConfigDir = s.ConfigDir
	}
	settings, err := mihomo.Load(req.ConfigDir)
	if err != nil {
		return zero, err
	}
	for _, r := range s.Instances {
		if r.Managed && samePath(r.ConfigPath, settings.ConfigPath) {
			if req.Kind == "" {
				req.Kind = "monthly"
			}
			err = a.changeProvider(ctx, s, r, mihomo.Change{Operation: "add", Name: req.Name, Kind: req.Kind, URL: req.URL})
			if err != nil {
				return zero, err
			}
			settings, err = mihomo.Load(settings.ConfigDir)
			settings.BackupPath = r.BackupPath
			return settings, err
		}
	}
	return zero, errors.New("该配置为只读，请先预览并确认初始化或接管")
}
