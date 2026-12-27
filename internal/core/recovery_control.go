package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"nexusbridge/internal/qbittorrent"
)

// ErrRecoveryNotPending 表示目标不是本次运行中等待人工处置的暂停恢复任务。
var ErrRecoveryNotPending = errors.New("目标不是待处理的暂停恢复任务")

// pendingRecovery 绑定当前 qB 客户端和添加时间，避免切换实例或重新添加后沿用旧授权。
type pendingRecovery struct {
	client  *qbittorrent.Client
	addedOn int64
}

func (a *App) clearPendingRecovery(hash string) {
	a.recoveryMu.Lock()
	delete(a.pendingRecoveries, hash)
	a.recoveryMu.Unlock()
}

// ControlRecoveryTorrent 仅允许手动启动或移除校验、启动失败后保留的暂停任务。
func (a *App) ControlRecoveryTorrent(ctx context.Context, hash, action string) (RecoveryActionResult, error) {
	hash, err := normalizeQBTorrentHash(hash)
	if err != nil || len(hash) != 40 {
		return RecoveryActionResult{}, fmt.Errorf("invalid recovery torrent hash")
	}
	action = strings.ToLower(strings.TrimSpace(action))
	if action != "start" && action != "delete" {
		return RecoveryActionResult{}, fmt.Errorf("unsupported recovery action %q", action)
	}
	lock := a.hashMutex(hash)
	if err := lock.Lock(ctx); err != nil {
		return RecoveryActionResult{}, err
	}
	defer lock.Unlock()
	a.recoveryMu.Lock()
	pending, ok := a.pendingRecoveries[hash]
	a.recoveryMu.Unlock()
	if !ok {
		return RecoveryActionResult{}, ErrRecoveryNotPending
	}
	qb, err := a.qbClient(ctx)
	if err != nil {
		return RecoveryActionResult{}, err
	}
	if pending.client != qb {
		a.clearPendingRecovery(hash)
		return RecoveryActionResult{}, ErrRecoveryNotPending
	}
	current, found, err := qb.FindTorrentByHash(ctx, hash)
	if err != nil {
		return RecoveryActionResult{}, err
	}
	if !found || current.AddedOn != pending.addedOn {
		a.clearPendingRecovery(hash)
		return RecoveryActionResult{}, ErrRecoveryNotPending
	}
	if !qbStopped(current.State) {
		return RecoveryActionResult{}, ErrRecoveryNotPending
	}
	defer a.invalidateQBPoll(hash)
	result := RecoveryActionResult{Hash: hash, Action: action}
	switch action {
	case "start":
		if err := qb.StartTorrents(ctx, []string{hash}); err != nil {
			return RecoveryActionResult{}, err
		}
		a.clearPendingRecovery(hash)
		torrent, found, err := qb.FindTorrentByHash(ctx, hash)
		if err != nil {
			return RecoveryActionResult{}, err
		}
		if found {
			status := statusFromQBTorrent(torrent, "recovery_action", time.Now())
			result.QBStatus = &status
		}
	case "delete":
		if err := qb.DeleteTorrents(ctx, []string{hash}, false); err != nil {
			return RecoveryActionResult{}, err
		}
		a.clearPendingRecovery(hash)
		result.Deleted = true
	}
	return result, nil
}

// errRecoveryTorrentReplaced 表示原任务已消失或被同哈希的新任务替换。
var errRecoveryTorrentReplaced = errors.New("原 qB 任务已消失或被替换，已终止操作")

// recoveryTorrent 仅返回本次添加的任务，首次添加响应缺少时间时从 qB 补取。
func recoveryTorrent(ctx context.Context, qb *qbittorrent.Client, hash string, expectedAddedOn int64) (qbittorrent.TorrentInfo, error) {
	torrent, found, err := qb.FindTorrentByHash(ctx, hash)
	if err != nil {
		return qbittorrent.TorrentInfo{}, err
	}
	if !found || (expectedAddedOn != 0 && torrent.AddedOn != expectedAddedOn) {
		return qbittorrent.TorrentInfo{}, errRecoveryTorrentReplaced
	}
	if torrent.AddedOn == 0 {
		return qbittorrent.TorrentInfo{}, fmt.Errorf("无法确认 qB 任务添加时间")
	}
	return torrent, nil
}

// verifyRecoveredTorrent 重试触发强制校验，并只接受暂停且完整的校验结果。
func verifyRecoveredTorrent(ctx context.Context, qb *qbittorrent.Client, hash string, expectedAddedOn int64) (qbittorrent.TorrentInfo, int, error) {
	var last qbittorrent.TorrentInfo
	var lastErr error
	for attempt := 1; attempt <= recoveryRecheckAttempts; attempt++ {
		// 先等添加时的初始状态稳定，避免将旧的 checkingResumeData 当成本次强制校验。
		// 映射前原路径不存在时，qB 会在初检后报告 missingFiles，此时也需要发起校验。
		before, err := waitRecoveryRecheckFinished(ctx, qb, hash, expectedAddedOn)
		if err != nil {
			return last, attempt - 1, err
		}
		var fullPieces int64
		if recoveryTorrentComplete(before) {
			if props, err := qb.GetTorrentProperties(ctx, hash); err == nil && props.PiecesNum == props.PiecesHave {
				fullPieces = props.PiecesNum
			}
			if _, err := recoveryTorrent(ctx, qb, hash, expectedAddedOn); err != nil {
				return last, attempt - 1, err
			}
		}
		if err := qb.RecheckTorrents(ctx, []string{hash}); err != nil {
			lastErr = fmt.Errorf("trigger recheck attempt %d: %w", attempt, err)
		} else {
			torrent, started, err := waitRecoveryRecheckStarted(ctx, qb, hash, before, fullPieces)
			last = torrent
			if errors.Is(err, errRecoveryTorrentReplaced) {
				return last, attempt, err
			}
			if err != nil {
				lastErr = err
			} else if started {
				if qbStopped(torrent.State) && !recoveryTorrentComplete(torrent) {
					return last, attempt, fmt.Errorf("recheck found missing pieces: state=%s amount_left=%d", torrent.State, torrent.AmountLeft)
				}
				checked, err := waitRecoveryRecheckFinished(ctx, qb, hash, expectedAddedOn)
				last = checked
				if err != nil {
					return last, attempt, err
				}
				if err := qb.StopTorrents(ctx, []string{hash}); err != nil {
					return last, attempt, fmt.Errorf("pause checked torrent: %w", err)
				}
				paused, err := waitRecoveryTorrentStopped(ctx, qb, hash, expectedAddedOn)
				if err != nil {
					return last, attempt, err
				}
				if !recoveryTorrentComplete(paused) {
					return paused, attempt, fmt.Errorf("recheck completed but torrent is incomplete: state=%s progress=%.6f amount_left=%d", paused.State, paused.Progress, paused.AmountLeft)
				}
				return paused, attempt, nil
			} else {
				lastErr = fmt.Errorf("recheck attempt %d did not enter a checking state", attempt)
			}
		}
		if attempt < recoveryRecheckAttempts {
			timer := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return last, attempt, ctx.Err()
			case <-timer.C:
			}
		}
	}
	return last, recoveryRecheckAttempts, lastErr
}

// waitRecoveryRecheckStarted 捕捉 checking，或通过无下载时的分片变化确认快速校验。
func waitRecoveryRecheckStarted(ctx context.Context, qb *qbittorrent.Client, hash string, before qbittorrent.TorrentInfo, fullPieces int64) (qbittorrent.TorrentInfo, bool, error) {
	deadline := time.Now().Add(recoveryRecheckStartTimeout)
	delay := 20 * time.Millisecond
	piecesReset := false
	var last qbittorrent.TorrentInfo
	for time.Now().Before(deadline) {
		torrent, err := recoveryTorrent(ctx, qb, hash, before.AddedOn)
		if err != nil {
			return last, false, err
		}
		last = torrent
		if recoveryTorrentChecking(torrent.State) {
			return torrent, true, nil
		}
		// skip_checking 可能始终显示 100%。qB 强制校验会清空已有分片，再按实际数据重建。
		if qbStopped(torrent.State) && torrent.DownloadedSession == before.DownloadedSession {
			missing := before.State == "missingFiles" && before.AmountLeft > 0 && before.Progress < 1
			if (missing || fullPieces > 0) && torrent.AmountLeft > 0 {
				return torrent, true, nil
			}
			if missing && recoveryTorrentComplete(torrent) &&
				torrent.CompletionOn > 0 && torrent.CompletionOn > before.CompletionOn &&
				torrent.TotalSize > 0 && torrent.Completed == torrent.TotalSize {
				return torrent, true, nil
			}
			if fullPieces > 0 && recoveryTorrentComplete(torrent) {
				props, err := qb.GetTorrentProperties(ctx, hash)
				if err == nil && props.PiecesNum == fullPieces {
					if piecesReset && props.PiecesHave == fullPieces {
						return torrent, true, nil
					}
					piecesReset = piecesReset || props.PiecesHave == 0
				}
			}
		}
		if err := waitRecoveryPoll(ctx, delay); err != nil {
			return last, false, err
		}
		delay = min(delay*2, recoveryRecheckPollInterval)
	}
	return last, false, nil
}

// waitRecoveryRecheckFinished 等待已开始的强制校验结束。
func waitRecoveryRecheckFinished(ctx context.Context, qb *qbittorrent.Client, hash string, expectedAddedOn int64) (qbittorrent.TorrentInfo, error) {
	deadline := time.Now().Add(recoveryRecheckFinishTimeout)
	for time.Now().Before(deadline) {
		torrent, err := recoveryTorrent(ctx, qb, hash, expectedAddedOn)
		if err != nil {
			return qbittorrent.TorrentInfo{}, err
		}
		if !recoveryTorrentChecking(torrent.State) {
			return torrent, nil
		}
		if err := waitRecoveryPoll(ctx, recoveryRecheckPollInterval); err != nil {
			return torrent, err
		}
	}
	return qbittorrent.TorrentInfo{}, fmt.Errorf("recheck did not finish within %s", recoveryRecheckFinishTimeout)
}

// waitRecoveryTorrentStopped 等待校验后的任务回到暂停状态。
func waitRecoveryTorrentStopped(ctx context.Context, qb *qbittorrent.Client, hash string, expectedAddedOn int64) (qbittorrent.TorrentInfo, error) {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		torrent, err := recoveryTorrent(ctx, qb, hash, expectedAddedOn)
		if err != nil {
			return qbittorrent.TorrentInfo{}, err
		}
		if qbStopped(torrent.State) {
			return torrent, nil
		}
		if err := waitRecoveryPoll(ctx, recoveryRecheckPollInterval); err != nil {
			return torrent, err
		}
	}
	return qbittorrent.TorrentInfo{}, fmt.Errorf("checked torrent did not enter a stopped state")
}

// recoveryTorrentChecking 判断 qB 状态是否正在校验。
func recoveryTorrentChecking(state string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(state)), "checking")
}

// recoveryTorrentComplete 判断任务是否已校验完成且保持暂停。
func recoveryTorrentComplete(torrent qbittorrent.TorrentInfo) bool {
	state := strings.ToLower(strings.TrimSpace(torrent.State))
	return torrent.Progress >= 1 && torrent.AmountLeft == 0 && (state == "pausedup" || state == "stoppedup")
}

// waitRecoveryPoll 等待下一次恢复状态轮询。
func waitRecoveryPoll(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	select {
	case <-ctx.Done():
		timer.Stop()
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// recoveryErrorString 把可选校验错误转换为响应文本。
func recoveryErrorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
