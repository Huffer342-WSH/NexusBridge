package core

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"nexusbridge/internal/qbittorrent"
	"nexusbridge/internal/storage"
)

const (
	RecoverySearchDatabase         = "database"
	RecoverySearchSite             = "site"
	RecoverySearchDatabaseThenSite = "database_then_site"
	RecoverySearchURL              = "url"
	recoveryRecheckAttempts        = 3
	recoveryRecheckStartTimeout    = 5 * time.Second
	recoveryRecheckFinishTimeout   = 30 * time.Minute
	recoveryRecheckPollInterval    = 250 * time.Millisecond
)

type recoveryTarget struct {
	Path          string
	SearchName    string
	DiskFiles     map[string]int64
	DiskFilePaths map[string]string
	IsFile        bool
}

type recoveryFileMapping struct {
	TorrentPath string
	NewPath     string
	Size        int64
}

// PreviewRecovery 按保留文件的完整大小集合查找可恢复的 torrent，不修改 qB 状态。
func (a *App) PreviewRecovery(ctx context.Context, request RecoveryPreviewRequest) (RecoveryPreview, error) {
	target, err := scanRecoveryPath(request.Path)
	if err != nil {
		return RecoveryPreview{}, err
	}
	return a.previewRecoveryTarget(ctx, request, target)
}

func (a *App) previewRecoveryTarget(ctx context.Context, request RecoveryPreviewRequest, target recoveryTarget) (RecoveryPreview, error) {
	searchMode := RecoverySearchURL
	if strings.TrimSpace(request.TorrentURL) == "" {
		var err error
		searchMode, err = normalizeRecoverySearchMode(request.SearchMode)
		if err != nil {
			return RecoveryPreview{}, err
		}
	}
	if err := a.checkRecoverySizeIndex(ctx, searchMode); err != nil {
		return RecoveryPreview{}, err
	}
	return a.previewRecoveryWithIndex(ctx, request, target, searchMode)
}

func (a *App) checkRecoverySizeIndex(ctx context.Context, searchMode string) error {
	if searchMode == RecoverySearchSite || searchMode == RecoverySearchURL {
		return nil
	}
	status, err := a.store.GetTorrentSizeIndexStatus(ctx)
	if err != nil {
		return err
	}
	if status.Pending > 0 {
		return fmt.Errorf("torrent size index is incomplete: %d of %d torrent files indexed; rebuild it first", status.Indexed, status.Total)
	}
	return nil
}

func (target recoveryTarget) preview(searchMode string) RecoveryPreview {
	return RecoveryPreview{
		Path: target.Path, FolderName: target.SearchName, SavePath: filepath.Dir(target.Path),
		SearchMode: searchMode, Source: "none", Matches: []RecoveryMatch{},
	}
}

// previewRecoveryWithIndex 在单项预览或整轮扫描已校验索引后执行匹配。
func (a *App) previewRecoveryWithIndex(ctx context.Context, request RecoveryPreviewRequest, target recoveryTarget, searchMode string) (RecoveryPreview, error) {
	preview := target.preview(searchMode)
	if searchMode == RecoverySearchURL {
		data, torrent, err := a.downloadRecoveryTorrentURL(ctx, request.TorrentURL, request.SiteIDs)
		if err != nil {
			return RecoveryPreview{}, err
		}
		preview.Evaluated = 1
		match, _, matched, err := a.recoveryMatchData(target, data, torrent, "url")
		if err != nil {
			return RecoveryPreview{}, err
		}
		if matched {
			preview.Matches = append(preview.Matches, match)
			preview.Source, preview.SavePath = "url", match.SavePath
		} else {
			preview.Source = "none"
		}
		preview.Category = a.recoveryCategory(ctx, request.Category, preview.SavePath)
		return preview, nil
	}
	requestedSiteIDs := trimmedRecoverySiteIDs(request.SiteIDs)
	seen := map[storage.TorrentKey]struct{}{}
	if searchMode != RecoverySearchSite {
		databaseFiles, err := a.store.ListTorrentFilesBySizes(ctx, recoveryTargetSizeCounts(target), requestedSiteIDs)
		if err != nil {
			return RecoveryPreview{}, err
		}
		for _, file := range databaseFiles {
			key := storage.TorrentKey{SiteID: file.SiteID, TorrentID: file.TorrentID}
			seen[key] = struct{}{}
			preview.Evaluated++
			match, _, matched, err := a.recoveryMatch(ctx, target, file, "database")
			if err != nil {
				return RecoveryPreview{}, err
			}
			if matched {
				preview.Matches = append(preview.Matches, match)
			}
		}
		if len(preview.Matches) > 0 || searchMode == RecoverySearchDatabase {
			preview.Source = "database"
			sortRecoveryMatches(preview.Matches)
			if len(preview.Matches) == 0 {
				preview.Source = "none"
			} else {
				preview.SavePath = preview.Matches[0].SavePath
			}
			preview.Category = a.recoveryCategory(ctx, request.Category, preview.SavePath)
			return preview, nil
		}
	}
	siteIDs, err := a.recoverySiteIDs(requestedSiteIDs)
	if err != nil {
		return RecoveryPreview{}, err
	}
	for _, siteID := range siteIDs {
		torrents, attempt := a.searchRecoverySite(ctx, siteID, preview.FolderName, recoveryTargetTotalSize(target))
		preview.SearchAttempts = append(preview.SearchAttempts, attempt)
		for _, torrent := range torrents {
			key := storage.TorrentKey{SiteID: torrent.SiteID, TorrentID: torrent.ID}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			file, ok, err := a.store.GetTorrentFile(ctx, key)
			if err != nil {
				return RecoveryPreview{}, err
			}
			if !ok || !file.HasData {
				continue
			}
			preview.Evaluated++
			match, _, matched, err := a.recoveryMatch(ctx, target, file, "site_search")
			if err != nil {
				return RecoveryPreview{}, err
			}
			if matched {
				preview.Matches = append(preview.Matches, match)
			}
		}
	}
	if len(preview.Matches) > 0 {
		preview.Source = "site_search"
	} else {
		preview.Source = "none"
	}
	sortRecoveryMatches(preview.Matches)
	if len(preview.Matches) > 0 {
		preview.SavePath = preview.Matches[0].SavePath
	}
	preview.Category = a.recoveryCategory(ctx, request.Category, preview.SavePath)
	return preview, nil
}

// RecoverFolder 按完整文件大小集合恢复 qB 任务，并只重命名 qB 内部文件路径。
func (a *App) RecoverFolder(ctx context.Context, request RecoveryRequest) (RecoveryResult, error) {
	previewRequest := RecoveryPreviewRequest{
		Path: request.Path, SearchMode: request.SearchMode, TorrentURL: request.TorrentURL, Category: request.Category,
	}
	if siteID := strings.TrimSpace(request.SiteID); siteID != "" {
		previewRequest.SiteIDs = []string{siteID}
	}
	target, err := scanRecoveryPath(request.Path)
	if err != nil {
		return RecoveryResult{}, err
	}
	torrentID := strings.TrimSpace(request.TorrentID)
	var data []byte
	var match RecoveryMatch
	var mappings []recoveryFileMapping
	var matched bool
	if strings.TrimSpace(request.TorrentURL) != "" {
		var torrent Torrent
		data, torrent, err = a.downloadRecoveryTorrentURL(ctx, request.TorrentURL, previewRequest.SiteIDs)
		if err != nil {
			return RecoveryResult{}, err
		}
		match, mappings, matched, err = a.recoveryMatchData(target, data, torrent, RecoverySearchURL)
		if err != nil {
			return RecoveryResult{}, err
		}
		if torrentID != "" && torrentID != torrent.ID {
			return RecoveryResult{}, fmt.Errorf("torrent_url does not match the selected torrent ID")
		}
	} else {
		preview, err := a.previewRecoveryTarget(ctx, previewRequest, target)
		if err != nil {
			return RecoveryResult{}, err
		}
		var selected RecoveryMatch
		var keys []string
		for _, candidate := range preview.Matches {
			if torrentID == "" || candidate.Torrent.ID == torrentID {
				selected = candidate
				keys = append(keys, candidate.Torrent.SiteID+"/"+candidate.Torrent.ID)
			}
		}
		if len(keys) == 0 {
			return RecoveryResult{}, fmt.Errorf("no torrent matches recovery folder %s", target.Path)
		}
		if len(keys) > 1 {
			return RecoveryResult{}, fmt.Errorf("multiple torrents match recovery folder %s: %s", target.Path, strings.Join(keys, ", "))
		}
		key := storage.TorrentKey{SiteID: selected.Torrent.SiteID, TorrentID: selected.Torrent.ID}
		file, ok, err := a.store.GetTorrentFile(ctx, key)
		if err != nil {
			return RecoveryResult{}, err
		}
		if !ok || !file.HasData {
			return RecoveryResult{}, fmt.Errorf("torrent file %s/%s is not persisted", key.SiteID, key.TorrentID)
		}
		data = file.Data
		match, mappings, matched, err = a.recoveryMatch(ctx, target, file, selected.Source)
		if err != nil {
			return RecoveryResult{}, err
		}
		if match.InfoHashV1 != selected.InfoHashV1 {
			return RecoveryResult{}, fmt.Errorf("selected torrent info hash changed during recovery")
		}
	}
	if !matched {
		return RecoveryResult{}, fmt.Errorf("recovery files no longer match the selected torrent file sizes")
	}
	// 使用本次实际提交的种子数据解析出的 v1 哈希，预览值只用于核对。
	hash := match.InfoHashV1
	if request.ExpectedInfoHash != "" && !strings.EqualFold(strings.TrimSpace(request.ExpectedInfoHash), hash) {
		return RecoveryResult{}, fmt.Errorf("expected_info_hash does not match the selected torrent")
	}
	lock := a.hashMutex(hash)
	if err := lock.Lock(ctx); err != nil {
		return RecoveryResult{}, err
	}
	defer lock.Unlock()
	qb, err := a.qbClient(ctx)
	if err != nil {
		return RecoveryResult{}, err
	}
	rootFolder, autoTMM := false, false
	qbCfg := a.effectiveQBConfig(ctx)
	category := firstNonEmpty(a.recoveryCategoryForExecution(ctx, request.Category, match.SavePath), qbCfg.Category)
	defer a.invalidateQBPoll(hash)
	original, err := a.addRecoveryTorrent(ctx, qb, hash, qbittorrent.AddOptions{
		Name: torrentFileName(match.Torrent), Data: data, SavePath: match.SavePath,
		Category: category, Tags: qbCfg.Tags, Paused: true, SkipChecking: true, RootFolder: &rootFolder, AutoTMM: &autoTMM,
	}, mappings)
	if err != nil {
		return RecoveryResult{}, err
	}
	a.invalidateQBFileIndex(hash)
	addedOn := original.AddedOn
	qbTorrent, attempts, verifyErr := verifyRecoveredTorrent(ctx, qb, hash, addedOn)
	if errors.Is(verifyErr, errRecoveryTorrentReplaced) {
		return RecoveryResult{}, verifyErr
	}
	verificationStatus := "verified"
	started := false
	canStart, canDelete := false, false
	if verifyErr != nil {
		verificationStatus = "failed"
	} else if current, err := recoveryTorrent(ctx, qb, hash, addedOn); err != nil {
		return RecoveryResult{}, err
	} else if !recoveryTorrentComplete(current) {
		verificationStatus = "failed"
		verifyErr = fmt.Errorf("校验后任务状态发生变化")
	} else if err := qb.StartTorrents(ctx, []string{hash}); err != nil {
		verificationStatus = "start_failed"
		verifyErr = fmt.Errorf("start verified recovered torrent: %w", err)
	} else {
		started = true
		if current, findErr := recoveryTorrent(ctx, qb, hash, addedOn); errors.Is(findErr, errRecoveryTorrentReplaced) {
			return RecoveryResult{}, findErr
		} else if findErr == nil {
			qbTorrent = current
		}
	}
	if verifyErr != nil {
		if _, err := recoveryTorrent(ctx, qb, hash, addedOn); err != nil {
			return RecoveryResult{}, err
		}
		_ = qb.StopTorrents(ctx, []string{hash})
		if paused, err := waitRecoveryTorrentStopped(ctx, qb, hash, addedOn); err == nil {
			qbTorrent = paused
			canStart, canDelete = true, true
			a.recoveryMu.Lock()
			a.pendingRecoveries[hash] = pendingRecovery{client: qb, addedOn: addedOn}
			a.recoveryMu.Unlock()
		} else if errors.Is(err, errRecoveryTorrentReplaced) {
			return RecoveryResult{}, err
		} else {
			verifyErr = fmt.Errorf("%w; cannot confirm stopped torrent: %v", verifyErr, err)
		}
	}
	if qbTorrent.Hash == "" {
		qbTorrent = original
	}
	status := statusFromQBTorrent(qbTorrent, "recovery", time.Now())
	if match.Source != RecoverySearchURL {
		if _, err := a.refreshTorrentQBSnapshot(ctx, match.Torrent, false); err != nil && ctx.Err() == nil {
			// qB 恢复已成功，快照失败不回滚新任务。
			status.Error = err.Error()
		}
	}
	return RecoveryResult{
		Path: target.Path, SavePath: match.SavePath, Category: category, Match: match, QBStatus: status,
		VerificationStatus: verificationStatus, VerificationError: recoveryErrorString(verifyErr), RecheckAttempts: attempts,
		Started: started, CanStart: canStart, CanDelete: canDelete,
	}, nil
}

// addRecoveryTorrent 在同哈希锁内完成添加与路径映射，返回后释放归属锁再进行长时间校验。
func (a *App) addRecoveryTorrent(ctx context.Context, qb *qbittorrent.Client, hash string, opts qbittorrent.AddOptions, mappings []recoveryFileMapping) (qbittorrent.TorrentInfo, error) {
	a.qbOwnershipMu.RLock()
	defer a.qbOwnershipMu.RUnlock()
	if _, exists, err := qb.FindTorrentByHash(ctx, hash); err != nil {
		return qbittorrent.TorrentInfo{}, err
	} else if exists {
		return qbittorrent.TorrentInfo{}, fmt.Errorf("qbittorrent torrent %s already exists", hash)
	}
	a.clearPendingRecovery(hash)
	added, err := qb.AddTorrentFileVerifiedResult(ctx, opts)
	if err != nil {
		return qbittorrent.TorrentInfo{}, err
	}
	if !added.Added {
		return qbittorrent.TorrentInfo{}, fmt.Errorf("qbittorrent torrent %s already exists", hash)
	}
	original, err := recoveryTorrent(ctx, qb, hash, added.Torrent.AddedOn)
	if err != nil {
		return qbittorrent.TorrentInfo{}, err
	}
	if opts.Category != "" {
		err = qb.SetTorrentCategory(ctx, []string{hash}, opts.Category)
	}
	if err == nil && len(mappings) > 0 {
		err = a.applyRecoveryFileMappings(ctx, qb, hash, original.AddedOn, mappings)
	}
	if err == nil || errors.Is(err, errRecoveryTorrentReplaced) {
		return original, err
	}
	if _, checkErr := recoveryTorrent(ctx, qb, hash, original.AddedOn); checkErr != nil {
		return original, fmt.Errorf("configure recovered torrent: %w; cannot confirm identity: %w", err, checkErr)
	}
	if cleanupErr := qb.DeleteTorrents(ctx, []string{hash}, false); cleanupErr != nil {
		return original, fmt.Errorf("configure recovered torrent: %w; cleanup failed: %w", err, cleanupErr)
	}
	return original, fmt.Errorf("configure recovered torrent: %w", err)
}
