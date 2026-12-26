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
	resolved, info, err := resolvePlaybackFile(task.SavePath, f.Name)
	if err != nil || info.Size() != f.Size || !sameFilesystemPath(resolved, filepath.Join(task.SavePath, rel)) {
		return checkedQBFile{}, fmt.Errorf("文件缺失、大小变化或路径含符号链接，已阻止删除")
	}
	return checkedQBFile{rel, resolved, info}, nil
}

// ensureExclusivePaths 只向保存目录可能重叠的任务查询文件，无法排除冲突时拒绝删除。
func ensureExclusivePaths(ctx context.Context, qb *qbittorrent.Client, hash string, targets map[int]checkedQBFile) error {
	tasks, err := qb.ListTorrents(ctx)
	if err != nil {
		return err
	}
	for _, other := range tasks {
		if strings.EqualFold(other.Hash, hash) {
			continue
		}
		root := filepath.Clean(other.SavePath)
		if real, err := filepath.EvalSymlinks(root); err == nil {
			root = real
		}
		possible := false
		for _, target := range targets {
			if sameFilesystemPath(other.ContentPath, target.absolute) {
				return fmt.Errorf("另一 qB 任务正在使用该文件")
			}
			rel, err := filepath.Rel(root, target.absolute)
			if err == nil && filepath.IsLocal(rel) {
				possible = true
				break
			}
		}
		if !possible {
			continue
		}
		files, err := qb.GetTorrentContents(ctx, other.Hash, nil)
		if err != nil || len(files) == 0 {
			return fmt.Errorf("无法确认其他任务的文件归属，已阻止删除")
		}
		for _, f := range files {
			path := filepath.Join(root, filepath.FromSlash(f.Name))
			if real, err := filepath.EvalSymlinks(path); err == nil {
				path = real
			}
			for _, target := range targets {
				if sameFilesystemPath(path, target.absolute) {
					return fmt.Errorf("另一 qB 任务正在使用该文件")
				}
			}
		}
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
func deleteQBFiles(ctx context.Context, qb *qbittorrent.Client, task qbittorrent.TorrentInfo, files []qbittorrent.TorrentContent, changes []QBFileChange, desired map[int]int) error {
	if len(desired) >= len(files) {
		return fmt.Errorf("删除全部文件请使用删除整个任务")
	}
	targets := map[int]checkedQBFile{}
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
	}
	if kept == 0 {
		return fmt.Errorf("请先选择其他文件下载，或使用任务删除菜单")
	}
	if err := checkSharedPieces(files, desired); err != nil {
		return err
	}
	hash := task.Hash
	ids := []string{hash}
	if err := ensureExclusivePaths(ctx, qb, hash, targets); err != nil {
		return err
	}
	if !qbStopped(task.State) {
		if err := qb.StopTorrents(ctx, ids); err != nil {
			return err
		}
	}
	paused, err := waitRecoveryTorrentStopped(ctx, qb, hash)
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
	if err := ensureExclusivePaths(ctx, qb, hash, targets); err != nil {
		return fmt.Errorf("任务已停止：%w", err)
	}
	current, found, err := qb.FindTorrentByHash(ctx, hash)
	if err != nil || !found || !qbStopped(current.State) || current.SavePath != paused.SavePath {
		return fmt.Errorf("任务已变化，未删除文件")
	}
	root, err := os.OpenRoot(paused.SavePath)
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
	if err := qb.RecheckTorrents(ctx, ids); err != nil {
		return fmt.Errorf("文件已删除，校验请求失败，任务保持停止：%w", err)
	}
	// 小种子可能在两次轮询之间完成校验。此时必须看到删除目标由完整变为缺失，
	// 不能只凭 stoppedUP 判断校验完成。
	checked, started, err := waitRecoveryRecheckStarted(ctx, qb, hash)
	if err != nil {
		return fmt.Errorf("文件已删除，读取校验状态失败：%w", err)
	}
	if started {
		checked, err = waitRecoveryRecheckFinished(ctx, qb, hash)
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
