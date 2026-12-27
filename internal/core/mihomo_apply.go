package core

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"nexusbridge/internal/mihomo"
)

// applyMihomo 在替换前持久化冻结状态与恢复点，异常退出后不能连续覆盖未知版本。
func (a *App) applyMihomo(ctx context.Context, s *mihomoRegistry, r *mihomoRecord, p pendingMihomo, old, next []byte) error {
	if r.Controller != "" && r.ReloadPath == "" {
		return errors.New("请先指定控制器所在机器的启动文件路径")
	}
	if err := s.checkOwner(r); err != nil {
		return err
	}
	if err := mihomo.CheckFile(r.ConfigPath, p.fileHash); err != nil {
		return err
	}
	if p.template.Snapshot != nil && p.templateHash != r.TemplateSHA256 {
		if err := a.store.SaveSetting(ctx, templateKey+p.templateHash, string(p.template.Snapshot)); err != nil {
			return err
		}
	}
	if old == nil {
		if err := os.MkdirAll(filepath.Dir(r.ConfigPath), 0700); err != nil {
			return err
		}
	}
	backup, err := mihomo.Backup(r.ConfigPath, old)
	if err != nil {
		return err
	}
	before := *r
	previous := r.MihomoBinding
	if previous.FileSHA256 != p.fileHash {
		// 重新接管外部版本失败或被撤销时，外部版本不能继承旧模板的管理权限。
		previous = MihomoBinding{FileSHA256: p.fileHash}
	}
	switch p.action {
	case "rollback":
		r.MihomoBinding = *r.Previous
	case "restore":
		r.MihomoBinding = MihomoBinding{}
	default:
		if !r.Managed {
			r.OriginalPath, r.OriginalSHA256 = backup, p.fileHash
		}
		r.Managed = true
		r.TemplateSHA256 = p.templateHash
	}
	r.FileSHA256 = mihomo.Digest(next)
	r.Fields = mihomo.Fingerprints(next)
	r.Previous, r.BackupPath = &previous, backup
	r.State, r.Frozen, r.Revision = "pending_reload", true, rand.Text()
	if err = a.saveRegistry(ctx, s); err != nil {
		*r = before
		retireMihomoBackup(r, backup, p.fileHash)
		return err
	}
	persist := func(cause error) error {
		if e := a.saveRegistry(context.WithoutCancel(ctx), s); e != nil {
			return errors.Join(cause, e)
		}
		// 只有恢复点落库后才清理被替代的滚动副本。初始备份和外部修改过的副本不动。
		if r.BackupPath != backup {
			retireMihomoBackup(r, backup, p.fileHash)
		} else if before.Previous != nil && before.BackupPath != before.OriginalPath && !before.Frozen && before.State != "source_error" {
			retireMihomoBackup(r, before.BackupPath, before.Previous.FileSHA256)
		}
		return cause
	}
	binary := os.Getenv("NEXUSBRIDGE_MIHOMO_BINARY")
	if err = mihomo.Replace(ctx, r.ConfigPath, p.fileHash, next, binary); err != nil {
		*r = before
		return persist(err)
	}
	if r.Controller == "" {
		r.Frozen = false
		return persist(nil)
	}
	client, err := mihomo.NewController(r.Controller, r.Secret)
	if err != nil {
		return persist(err)
	}
	loadErr := reloadMihomo(ctx, client, r.ReloadPath, old, next)
	switch {
	case loadErr == nil:
		r.State, r.Frozen = "running", false
		return persist(nil)
	case errors.Is(loadErr, mihomo.ErrNoNodes) && p.action != "edit":
		r.State, r.Frozen = "source_error", false
		return persist(loadErr)
	case !errors.Is(loadErr, mihomo.ErrReload) && !errors.Is(loadErr, mihomo.ErrMismatch) && !errors.Is(loadErr, mihomo.ErrNoNodes) && !errors.Is(loadErr, mihomo.ErrAuth):
		r.State = "uncertain"
		return persist(loadErr)
	}
	// 明确拒绝、版本不符或改址后零节点，优先恢复旧文件。请求中断不能跳过恢复。
	recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()
	if err = mihomo.Replace(recovery, r.ConfigPath, r.FileSHA256, old, binary); err != nil {
		r.State = "rollback_failed"
		return persist(errors.Join(loadErr, err))
	}
	*r = before
	r.Revision = rand.Text()
	if old != nil {
		if err = reloadMihomo(recovery, client, r.ReloadPath, next, old); err != nil {
			r.State, r.Frozen = "rollback_failed", true
			r.FileSHA256, r.Fields = p.fileHash, mihomo.Fingerprints(old)
			return persist(errors.Join(loadErr, err))
		}
	}
	return persist(loadErr)
}

func retireMihomoBackup(r *mihomoRecord, path, hash string) {
	if path == "" || path == r.BackupPath || path == r.OriginalPath || filepath.Dir(path) != filepath.Dir(r.ConfigPath) {
		return
	}
	name := filepath.Base(path)
	if strings.HasPrefix(name, ".nexusbridge-") && strings.HasSuffix(name, ".bak") && mihomo.CheckFile(path, hash) == nil {
		_ = os.Remove(path)
	}
}

func reloadMihomo(ctx context.Context, client *mihomo.Controller, path string, old, next []byte) error {
	want, err := mihomo.Inspect(next)
	if err != nil {
		return err
	}
	err = client.Reload(ctx, path)
	if err == nil {
		return client.Verify(ctx, want)
	}
	if !errors.Is(err, mihomo.ErrTimeout) {
		return err
	}
	// 超时后即使原请求已取消，也给回查独立时限。相同名单不能证明改址或规则更新成功。
	check, cancel := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
	defer cancel()
	verify := client.Verify(check, want)
	prev, e := mihomo.Inspect(old)
	if e != nil || (slices.Equal(prev.Groups, want.Groups) && slices.EqualFunc(prev.Providers, want.Providers, func(a, b mihomo.Provider) bool { return a.Name == b.Name })) {
		return mihomo.ErrTimeout
	}
	if verify == nil || errors.Is(verify, mihomo.ErrNoNodes) {
		return verify
	}
	return mihomo.ErrTimeout
}

// RecoverMihomo 重新加载并核实冻结版本，不能借解冻覆盖外部编辑。
func (a *App) RecoverMihomo(ctx context.Context, id string) error {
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
	if !r.Frozen && !r.Managed {
		return errors.New("没有待恢复的管理版本")
	}
	if err = s.checkOwner(r); err != nil {
		return err
	}
	data, err := mihomo.ReadFile(r.ConfigPath)
	if err != nil {
		return err
	}
	if mihomo.Digest(data) != r.FileSHA256 {
		return errors.New("文件已被外部修改，不能解冻")
	}
	if r.Controller == "" {
		return errors.New("请先连接控制器以核实运行状态")
	}
	client, err := mihomo.NewController(r.Controller, r.Secret)
	if err != nil {
		return err
	}
	if err = reloadMihomo(ctx, client, r.ReloadPath, data, data); err != nil {
		return err
	}
	if err = mihomo.CheckFile(r.ConfigPath, r.FileSHA256); err != nil {
		return err
	}
	r.State, r.Frozen, r.Revision = "running", false, rand.Text()
	return a.saveRegistry(ctx, s)
}
