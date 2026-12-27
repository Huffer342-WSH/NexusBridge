// Package core 提供 qBittorrent 配置、发送和状态协调服务。
package core

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"nexusbridge/internal/config"
	"nexusbridge/internal/qbittorrent"
	"nexusbridge/internal/storage"
)

// GetTorrentQBStatus 实时查询本地种子对应的 qBittorrent 状态。
func (a *App) GetTorrentQBStatus(ctx context.Context, siteID, torrentID string, weakMatch bool) (QBTorrentStatus, error) {
	torrent, err := a.getTorrent(ctx, siteID, torrentID)
	if err != nil {
		return QBTorrentStatus{}, err
	}
	return a.refreshTorrentQBSnapshot(ctx, torrent, weakMatch)
}

// SyncQB 全量同步站点种子和 qB 的关联。
func (a *App) SyncQB(ctx context.Context) (QBSyncResult, error) {
	qb, err := a.qbClient(ctx)
	if err != nil {
		return QBSyncResult{}, err
	}
	qbTorrents, err := qb.ListTorrents(ctx)
	if err != nil {
		return QBSyncResult{}, err
	}
	matched, updated, removed, detailFailed, err := a.syncTorrentQBSnapshots(ctx, qb, qbTorrents)
	if err != nil {
		return QBSyncResult{}, err
	}
	return QBSyncResult{
		TorrentMatched: matched, TorrentUpdated: updated, TorrentRemoved: removed, DetailFailed: detailFailed,
	}, nil
}

// GetQBittorrentConfig 读取 qBittorrent 配置。
func (a *App) GetQBittorrentConfig(ctx context.Context) config.QBittorrentConfig {
	return a.effectiveQBConfig(ctx)
}

// SaveQBittorrentConfig 保存 qBittorrent 配置。
func (a *App) SaveQBittorrentConfig(ctx context.Context, cfg config.QBittorrentConfig) (config.QBittorrentConfig, error) {
	cfg = config.NormalizeQBittorrentConfig(cfg)
	if cfg.AuthMode == "" {
		cfg.AuthMode = "uid"
	}
	if cfg.Username == "" && cfg.UserID != "" {
		cfg.Username = cfg.UserID
	}
	if cfg.UserID == "" && cfg.Username != "" {
		cfg.UserID = cfg.Username
	}
	if a.cfg.RuntimeConfigPath != "" {
		if err := config.SaveQBittorrentConfigFile(a.cfg.RuntimeConfigPath, cfg); err != nil {
			return config.QBittorrentConfig{}, err
		}
	}
	if err := a.store.SaveSetting(ctx, storage.QBittorrentSettingKey, qbSecrets{
		APIKey: cfg.APIKey, Password: cfg.Password,
	}); err != nil {
		return config.QBittorrentConfig{}, err
	}
	nonSecret := cfg
	nonSecret.APIKey = ""
	nonSecret.Password = ""
	a.qbConfigMu.Lock()
	a.cfg.QBittorrent = nonSecret
	a.qbConfigMu.Unlock()
	a.resetQBFileIndex()
	if err := a.applyNetworkConfig(ctx); err != nil {
		return config.QBittorrentConfig{}, err
	}
	a.qbMu.Lock()
	a.qbCached, a.qbCacheKey = nil, ""
	a.qbMu.Unlock()
	a.qbPollMu.Lock()
	a.qbPollRID, a.qbPollRevision = 0, 0
	a.qbPollLastAt = time.Time{}
	a.qbRuntimeMu.Lock()
	clear(a.qbRuntime)
	a.qbRuntimeReady = false
	a.qbRuntimeMu.Unlock()
	a.qbPollMu.Unlock()
	return cfg, nil
}

// attachQBStatuses 按已保存的种子哈希批量查询实时状态，仅在显式要求时按标题弱匹配。
func (a *App) attachQBStatuses(ctx context.Context, torrents []Torrent, weakMatch bool) {
	if len(torrents) == 0 {
		return
	}
	fetchedAt := time.Now()
	qb, err := a.qbClient(ctx)
	var items []qbittorrent.TorrentInfo
	if err == nil {
		items, err = qb.ListTorrents(ctx)
	}
	index := newQBTorrentIndex(items)
	for i := range torrents {
		t := &torrents[i]
		status := QBTorrentStatus{Available: true, Source: "none", FetchedAt: fetchedAt}
		if err != nil {
			status.Available, status.Source, status.Error = false, "unavailable", err.Error()
		} else if hash := strings.ToLower(strings.TrimSpace(t.InfoHashV1)); hash != "" {
			if item, ok := index.byHash[hash]; ok {
				status = statusFromQBTorrent(item, "hash", fetchedAt)
			}
		} else if weakMatch {
			if item, ok := index.byName[normalizeQBName(t.Title)]; ok {
				status = statusFromQBTorrent(item, "weak_title", fetchedAt)
			}
		}
		t.QBStatus = &status
	}
}

// statusFromQBTorrent 将 qB 原生任务转换为领域状态。
func statusFromQBTorrent(qbTorrent qbittorrent.TorrentInfo, source string, fetchedAt time.Time) QBTorrentStatus {
	snapshot := qbSnapshotFromTorrent(storage.TorrentKey{}, qbTorrent, qbittorrent.TorrentProperties{}, false, fetchedAt)
	status := qbStatusFromSnapshot(snapshot)
	status.Source = source
	// 实时接口保持 qB 列表响应的原始标签、大小和完成量语义。
	status.Tags = qbTorrent.Tags
	status.Size = qbTorrent.Size
	status.Completed = qbTorrent.Completed
	return status
}

type qbTorrentIndex struct {
	byHash map[string]qbittorrent.TorrentInfo
	byName map[string]qbittorrent.TorrentInfo
}

// newQBTorrentIndex 创建按 hash 和名称查询的 qB 索引。
func newQBTorrentIndex(torrents []qbittorrent.TorrentInfo) qbTorrentIndex {
	index := qbTorrentIndex{byHash: make(map[string]qbittorrent.TorrentInfo, len(torrents)), byName: make(map[string]qbittorrent.TorrentInfo, len(torrents))}
	for _, torrent := range torrents {
		if torrent.Hash != "" {
			index.byHash[strings.ToLower(torrent.Hash)] = torrent
		}
		if name := normalizeQBName(torrent.Name); name != "" {
			index.byName[name] = torrent
		}
	}
	return index
}

// normalizeQBName 规范化用于兼容匹配的 qB 名称。
func normalizeQBName(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// qbClient 按当前有效配置创建 qBittorrent 客户端。
func (a *App) qbClient(ctx context.Context) (*qbittorrent.Client, error) {
	cfg := a.effectiveQBConfig(ctx)
	cacheKey := fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%s\x00%s", cfg.AuthMode, cfg.URL, cfg.APIKey, cfg.Username, cfg.UserID, cfg.Password)
	a.qbMu.Lock()
	defer a.qbMu.Unlock()
	if a.qbCached != nil && a.qbCacheKey == cacheKey {
		return a.qbCached, nil
	}
	client, err := qbittorrent.NewWithTransport(qbittorrent.Config{
		AuthMode: cfg.AuthMode,
		URL:      cfg.URL,
		APIKey:   cfg.APIKey,
		Username: cfg.Username,
		UserID:   cfg.UserID,
		Password: cfg.Password,
		Category: cfg.Category,
		Tags:     cfg.Tags,
	}, &a.httpTransport)
	if err != nil {
		return nil, err
	}
	a.qbCached, a.qbCacheKey = client, cacheKey
	return client, nil
}

type qbSecrets struct {
	APIKey   string `json:"api_key"`
	Password string `json:"password"`
}

func (a *App) initializeQBConfig(ctx context.Context) error {
	a.qbConfigMu.RLock()
	fileConfig := a.cfg.QBittorrent
	a.qbConfigMu.RUnlock()
	var stored qbSecrets
	var storedDocument map[string]json.RawMessage
	found, err := a.store.LoadSetting(ctx, storage.QBittorrentSettingKey, &storedDocument)
	if err != nil {
		return err
	}
	if found {
		_ = json.Unmarshal(storedDocument["api_key"], &stored.APIKey)
		_ = json.Unmarshal(storedDocument["password"], &stored.Password)
	}
	importedFileSecret := stored.APIKey == "" && fileConfig.APIKey != "" ||
		stored.Password == "" && fileConfig.Password != ""
	if stored.APIKey == "" {
		stored.APIKey = fileConfig.APIKey
	}
	if stored.Password == "" {
		stored.Password = fileConfig.Password
	}
	secretOnly := len(storedDocument) == 2 && storedDocument["api_key"] != nil && storedDocument["password"] != nil
	if (!found && (stored.APIKey != "" || stored.Password != "")) || found && (!secretOnly || importedFileSecret) {
		if err := a.store.SaveSetting(ctx, storage.QBittorrentSettingKey, stored); err != nil {
			return err
		}
	}
	if a.cfg.RuntimeConfigPath != "" && (fileConfig.APIKey != "" || fileConfig.Password != "") {
		if err := config.SaveQBittorrentConfigFile(a.cfg.RuntimeConfigPath, fileConfig); err != nil {
			return err
		}
	}
	a.qbConfigMu.Lock()
	a.cfg.QBittorrent.APIKey = ""
	a.cfg.QBittorrent.Password = ""
	a.qbConfigMu.Unlock()
	return nil
}

// effectiveQBConfig 合并 JSON 中的非敏感配置和数据库中的 qB 密钥。
func (a *App) effectiveQBConfig(ctx context.Context) config.QBittorrentConfig {
	a.qbConfigMu.RLock()
	cfg := a.cfg.QBittorrent
	a.qbConfigMu.RUnlock()
	var stored qbSecrets
	if ok, err := a.store.LoadSetting(ctx, storage.QBittorrentSettingKey, &stored); err == nil && ok {
		cfg.APIKey = stored.APIKey
		cfg.Password = stored.Password
	}
	if cfg.AuthMode == "" {
		cfg.AuthMode = "uid"
	}
	if cfg.Username == "" && cfg.UserID != "" {
		cfg.Username = cfg.UserID
	}
	if cfg.UserID == "" && cfg.Username != "" {
		cfg.UserID = cfg.Username
	}
	if cfg.Tags == nil {
		cfg.Tags = []string{}
	}
	return config.NormalizeQBittorrentConfig(cfg)
}

// torrentFileName 生成上传给 qB 的 torrent 文件名。
func torrentFileName(torrent Torrent) string {
	name := strings.TrimSpace(torrent.SiteID + "-" + torrent.ID)
	if name == "-" {
		name = "nexusbridge"
	}
	replacer := strings.NewReplacer("\\", "_", "/", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	return replacer.Replace(name) + ".torrent"
}
