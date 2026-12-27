package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"nexusbridge/internal/qbittorrent"
)

// checkedQBFile 将原始文件身份绑定到任务保存根目录内的一个普通文件。
type checkedQBFile struct {
	relative string
	absolute string
	info     os.FileInfo
}

func checkQBFile(task qbittorrent.TorrentInfo, f qbittorrent.TorrentContent) (checkedQBFile, error) {
	rel := filepath.FromSlash(f.Name)
	if !filepath.IsAbs(task.SavePath) || !filepath.IsLocal(rel) || filepath.Clean(rel) != rel || f.Progress < 1 || f.Size <= 0 {
		return checkedQBFile{}, fmt.Errorf("只能删除保存目录内已完成的普通文件")
	}
	root, err := resolveQBPath(task.SavePath)
	if err != nil {
		return checkedQBFile{}, err
	}
	resolved, err := resolveQBPath(filepath.Join(task.SavePath, rel))
	if err != nil || !sameFilesystemPath(resolved, filepath.Join(root, rel)) {
		return checkedQBFile{}, fmt.Errorf("文件路径含链接，已阻止删除")
	}
	info, err := os.Lstat(resolved)
	if err != nil || !info.Mode().IsRegular() || info.Size() != f.Size {
		return checkedQBFile{}, fmt.Errorf("文件缺失、大小变化或不是普通文件，已阻止删除")
	}
	return checkedQBFile{rel, resolved, info}, nil
}

// resolveQBPath 逐层解析链接。未下载的文件可缺失，但其现存父目录也必须解析为实际路径。
func resolveQBPath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("qB 未提供绝对路径")
	}
	path = filepath.Clean(path)
resolve:
	for links := 0; links <= 40; links++ {
		root := filepath.VolumeName(path) + string(filepath.Separator)
		real := root
		parts := strings.Split(strings.TrimPrefix(path, root), string(filepath.Separator))
		for i, part := range parts {
			real = filepath.Join(real, part)
			info, err := os.Lstat(real)
			if os.IsNotExist(err) {
				return path, nil
			}
			if err != nil {
				return "", err
			}
			// Go 在 Windows 上将目录联接标记为 ModeIrregular，EvalSymlinks 不会展开它。
			if info.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0 {
				continue
			}
			var link string
			if info.Mode()&os.ModeSymlink != 0 {
				link, err = filepath.EvalSymlinks(real)
			} else {
				link, err = os.Readlink(real)
			}
			if err != nil {
				return "", err
			}
			if !filepath.IsAbs(link) {
				return "", fmt.Errorf("无法确认 qB 文件链接目标")
			}
			path = filepath.Join(link, filepath.Join(parts[i+1:]...))
			continue resolve
		}
		return real, nil
	}
	return "", fmt.Errorf("qB 文件路径包含过多链接")
}

// liveQBFilePaths 实时读取全部文件，包括未完成和已跳过的文件。
func liveQBFilePaths(ctx context.Context, qb *qbittorrent.Client, task qbittorrent.TorrentInfo) ([]string, error) {
	files, err := qb.GetTorrentContents(ctx, task.Hash, nil)
	if err != nil {
		return nil, fmt.Errorf("无法读取 qB 任务文件清单：%w", err)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("qB 任务文件清单为空")
	}
	paths := make([]string, 0, len(files))
	for _, f := range files {
		rel := filepath.FromSlash(f.Name)
		if !filepath.IsLocal(rel) || filepath.Clean(rel) != rel || rel == "." {
			return nil, fmt.Errorf("qB 任务文件路径无效")
		}
		path, err := resolveQBPath(filepath.Join(task.SavePath, rel))
		if err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// ensureExclusivePaths 只向保存目录或内容路径可能重叠的任务查询文件，无法排除冲突时拒绝删除。
func ensureExclusivePaths(ctx context.Context, qb *qbittorrent.Client, task qbittorrent.TorrentInfo, targets []string) error {
	tasks, err := qb.ListTorrents(ctx)
	if err != nil {
		return err
	}
	// 预先收集目标路径及其父目录，路径不同时还需核实实体身份。
	paths := make(map[string]bool, len(targets))
	dirs := make(map[string]bool)
	identities := make([]os.FileInfo, 0, len(targets))
	for _, target := range targets {
		path := normalizedFilesystemPath(target)
		paths[path] = true
		if info, err := os.Stat(target); err == nil {
			identities = append(identities, info)
		} else if !os.IsNotExist(err) {
			return err
		}
		for dir := filepath.Dir(path); !dirs[dir]; dir = filepath.Dir(dir) {
			dirs[dir] = true
		}
	}
	// 路径不同的硬链接或挂载别名仍可能指向同一文件。
	checkIdentity := func(info os.FileInfo) error {
		// 下载中的文件大小可能在两次 Stat 之间变化。
		for _, target := range identities {
			if os.SameFile(target, info) {
				return fmt.Errorf("另一 qB 任务正在使用该文件")
			}
		}
		return nil
	}
	found := false
	for _, other := range tasks {
		if strings.EqualFold(other.Hash, task.Hash) {
			if other.AddedOn != task.AddedOn || !sameFilesystemPath(other.SavePath, task.SavePath) {
				return fmt.Errorf("目标任务或保存目录已变化")
			}
			found = true
			continue
		}
		root, err := resolveQBPath(other.SavePath)
		if err != nil {
			return err
		}
		var content string
		if other.ContentPath != "" {
			content, err = resolveQBPath(other.ContentPath)
			if err != nil {
				return err
			}
		}
		contentKey := normalizedFilesystemPath(content)
		if paths[contentKey] {
			return fmt.Errorf("另一 qB 任务正在使用该文件")
		}
		if !dirs[normalizedFilesystemPath(root)] && !dirs[contentKey] && !sameFilesystemPath(other.SavePath, task.SavePath) {
			// 两个不同的目录仍可能通过子目录联接指向同一文件。仅在内容路径
			// 已确定为其他单文件或目录不存在时，才可排除内部链接。
			info, err := os.Stat(firstNonEmpty(content, root))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if !info.IsDir() {
				if err := checkIdentity(info); err != nil {
					return err
				}
				continue
			}
		}
		files, err := liveQBFilePaths(ctx, qb, other)
		if err != nil {
			return fmt.Errorf("无法确认其他任务的文件归属，已阻止删除：%w", err)
		}
		for _, path := range files {
			if paths[normalizedFilesystemPath(path)] {
				return fmt.Errorf("另一 qB 任务正在使用该文件")
			}
			info, err := os.Stat(path)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if err := checkIdentity(info); err != nil {
				return err
			}
		}
	}
	if !found {
		return fmt.Errorf("目标任务已不在 qB 清单中")
	}
	return nil
}

// checkSharedPieces 在停止任务前排除与保留文件共享的边界分片。
// qB 的 piece_range 两端均包含在内。相邻的非空文件只可能共用边界分片。
func checkSharedPieces(files []qbittorrent.TorrentContent, deleting map[int]int) error {
	boundaries := make(map[int]bool)
	for _, f := range files {
		if f.Size == 0 {
			continue
		}
		if len(f.PieceRange) != 2 || f.PieceRange[0] < 0 || f.PieceRange[1] < f.PieceRange[0] {
			return fmt.Errorf("无法核实文件分片范围，未删除文件")
		}
		_, remove := deleting[f.Index]
		for _, piece := range f.PieceRange {
			if other, found := boundaries[piece]; found && other != remove {
				return fmt.Errorf("所选文件与保留文件共享分片，删除会影响校验。请仅取消下载或保留文件")
			}
			boundaries[piece] = remove
		}
	}
	return nil
}

// deleteQBFiles 停止任务后核实文件身份，逐项删除并校验保留的数据。失败时不自动恢复下载。
func (a *App) deleteQBFiles(ctx context.Context, qb *qbittorrent.Client, task qbittorrent.TorrentInfo, files []qbittorrent.TorrentContent, changes []QBFileChange, desired map[int]int) error {
	if len(desired) >= len(files) {
		return fmt.Errorf("删除全部文件请使用删除整个任务")
	}
	targets := map[int]checkedQBFile{}
	paths := make([]string, 0, len(desired))
	kept := 0
	for _, f := range files {
		if _, ok := desired[f.Index]; !ok {
			if f.Priority > 0 {
				kept++
			}
			continue
		}
		target, err := checkQBFile(task, f)
		if err != nil {
			return err
		}
		targets[f.Index] = target
		paths = append(paths, target.absolute)
	}
	if kept == 0 {
		return fmt.Errorf("请先选择其他文件下载，或使用任务删除菜单")
	}
	if err := checkSharedPieces(files, desired); err != nil {
		return err
	}
	hash := task.Hash
	ids := []string{hash}
	if err := ensureExclusivePaths(ctx, qb, task, paths); err != nil {
		return err
	}
	if !qbStopped(task.State) {
		if err := qb.StopTorrents(ctx, ids); err != nil {
			return err
		}
	}
	paused, err := waitRecoveryTorrentStopped(ctx, qb, hash, task.AddedOn)
	if err != nil {
		return fmt.Errorf("任务未确认停止，未删除文件：%w", err)
	}
	if paused.SavePath != task.SavePath {
		return fmt.Errorf("保存路径已变化，任务已停止")
	}
	files, err = qb.GetTorrentContents(ctx, hash, nil)
	if err != nil {
		return fmt.Errorf("任务已停止，无法重新读取文件：%w", err)
	}
	if _, err = validateQBChanges(files, changes, true); err != nil {
		return fmt.Errorf("任务已停止：%w", err)
	}
	if err := applyFilePriorities(ctx, qb, hash, files, desired); err != nil {
		return fmt.Errorf("任务已停止，未删除文件：%w", err)
	}
	fresh, err := qb.GetTorrentContents(ctx, hash, nil)
	if err != nil {
		return err
	}
	if _, err := validateQBChanges(fresh, changes, true); err != nil {
		return fmt.Errorf("qB 已移动文件或清单已变化，任务已停止，未删除文件")
	}
	if err := a.removeExclusiveQBFiles(ctx, qb, task, paths, fresh, targets); err != nil {
		return err
	}
	if err := qb.RecheckTorrents(ctx, ids); err != nil {
		return fmt.Errorf("文件已删除，校验请求失败，任务保持停止：%w", err)
	}
	// 小种子可能在两次轮询之间完成校验。此时必须看到删除目标由完整变为缺失，
	// 不能只凭 stoppedUP 判断校验完成。
	checked, started, err := waitRecoveryRecheckStarted(ctx, qb, hash, paused, 0)
	if err != nil {
		return fmt.Errorf("文件已删除，读取校验状态失败：%w", err)
	}
	if started {
		checked, err = waitRecoveryRecheckFinished(ctx, qb, hash, task.AddedOn)
		if err != nil {
			return fmt.Errorf("文件已删除，尚未确认校验结果：%w", err)
		}
	}
	if !qbStopped(checked.State) {
		return fmt.Errorf("文件已删除，但任务状态已变化，请检查 qB")
	}
	remaining, err := qb.GetTorrentContents(ctx, hash, nil)
	if err != nil || len(remaining) != len(files) {
		return fmt.Errorf("文件已删除，未能核实剩余清单，请手动检查")
	}
	previous := make(map[int]qbittorrent.TorrentContent, len(files))
	for _, f := range files {
		previous[f.Index] = f
	}
	for _, f := range remaining {
		old, ok := previous[f.Index]
		if !ok || old.Name != f.Name || old.Size != f.Size {
			return fmt.Errorf("文件已删除，但清单发生变化，未自动启动")
		}
		delete(previous, f.Index)
		if _, removed := desired[f.Index]; removed {
			if f.Priority != 0 || (!started && (old.Progress < 1 || f.Progress >= 1)) {
				return fmt.Errorf("文件已删除，未能确认跳过设置和校验结果，请检查 qB")
			}
			continue
		}
		if old.Priority != f.Priority {
			return fmt.Errorf("保留文件的选择已变化，未自动启动")
		}
		if old.Priority > 0 && old.Progress >= 1 && f.Progress < 1 {
			return fmt.Errorf("文件已删除，校验发现保留文件缺少分片，请手动恢复下载")
		}
	}
	if !qbStopped(task.State) {
		if err := qb.StartTorrents(ctx, ids); err != nil {
			return fmt.Errorf("文件已删除并校验，恢复运行失败：%w", err)
		}
	}
	return nil
}

// removeExclusiveQBFiles 将最后一次实时核验和磁盘删除串行化，校验等待不占用归属锁。
func (a *App) removeExclusiveQBFiles(ctx context.Context, qb *qbittorrent.Client, task qbittorrent.TorrentInfo, paths []string, fresh []qbittorrent.TorrentContent, targets map[int]checkedQBFile) error {
	a.qbOwnershipMu.Lock()
	defer a.qbOwnershipMu.Unlock()
	if err := ensureExclusivePaths(ctx, qb, task, paths); err != nil {
		return fmt.Errorf("任务已停止：%w", err)
	}
	current, found, err := qb.FindTorrentByHash(ctx, task.Hash)
	if err != nil || !found || current.AddedOn != task.AddedOn || !qbStopped(current.State) || current.SavePath != task.SavePath {
		return fmt.Errorf("任务已变化，未删除文件")
	}
	root, err := os.OpenRoot(task.SavePath)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, f := range fresh {
		target, ok := targets[f.Index]
		if !ok {
			continue
		}
		if f.Priority != 0 {
			return fmt.Errorf("文件优先级已变化，已阻止删除")
		}
		info, err := root.Lstat(target.relative)
		if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, target.info) || info.Size() != target.info.Size() {
			return fmt.Errorf("文件已移动或变化，未删除文件，任务保持停止")
		}
	}
	removed := 0
	for _, target := range targets {
		info, err := root.Lstat(target.relative)
		if err != nil || !os.SameFile(info, target.info) || !info.Mode().IsRegular() || ctx.Err() != nil {
			return fmt.Errorf("目标变化或请求取消，已删除 %d 个文件，任务保持停止", removed)
		}
		if err := root.Remove(target.relative); err != nil {
			return fmt.Errorf("已删除 %d 个文件，其余删除失败，任务保持停止：%w", removed, err)
		}
		removed++
	}
	return nil
}
