package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"nexusbridge/internal/network"
)

const (
	DefaultHost                                    = "0.0.0.0"
	DefaultPort                                    = 8090
	DefaultStoragePath                             = "nexusbridge.db"
	defaultSQLiteBusyTimeoutMillis                 = 10_000
	defaultSQLiteMaxOpenConnections                = 4
	defaultSQLiteCacheKiB                          = 16 * 1024
	defaultSQLiteMmapBytes                   int64 = 64 * 1024 * 1024
	defaultQBSyncIntervalSeconds                   = 3
	minQBSyncIntervalSeconds                       = 2
	maxQBSyncIntervalSeconds                       = 60
	defaultQBInactiveSyncIntervalSeconds           = 30
	minQBInactiveSyncIntervalSeconds               = 10
	maxQBInactiveSyncIntervalSeconds               = 300
	defaultQBDisconnectedSyncIntervalSeconds       = 60
	minQBDisconnectedSyncIntervalSeconds           = 15
	maxQBDisconnectedSyncIntervalSeconds           = 600
)

type Config struct {
	RuntimeConfigPath string               `json:"-"`
	Server            ServerConfig         `json:"server"`
	Storage           StorageConfig        `json:"storage"`
	SitesDir          string               `json:"sites_dir"`
	Logging           LoggingConfig        `json:"logging"`
	Auth              AuthConfig           `json:"auth"`
	QBittorrent       QBittorrentConfig    `json:"qbittorrent"`
	Network           NetworkConfig        `json:"network"`
	VideoThumbnail    VideoThumbnailConfig `json:"video_thumbnail"`
}

type ServerConfig struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

type StorageConfig struct {
	Path   string       `json:"path"`
	SQLite SQLiteConfig `json:"sqlite"`
}

// SQLiteConfig 描述本地 SQLite 的可调连接与缓存参数。
type SQLiteConfig struct {
	BusyTimeoutMillis int    `json:"busy_timeout_millis"`
	MaxOpenConns      int    `json:"max_open_conns"`
	CacheKiB          int    `json:"cache_kib"`
	MmapBytes         int64  `json:"mmap_bytes"`
	Synchronous       string `json:"synchronous"`
}

type LoggingConfig struct {
	Level             string `json:"level"`
	File              string `json:"file"`
	LogSensitiveFetch bool   `json:"log_sensitive_fetch"`
}

type AuthConfig struct {
	Enabled  bool   `json:"enabled"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type QBittorrentConfig struct {
	AuthMode                        string   `json:"auth_mode"`
	URL                             string   `json:"url"`
	APIKey                          string   `json:"api_key"`
	Username                        string   `json:"username"`
	UserID                          string   `json:"user_id"`
	Password                        string   `json:"password"`
	Category                        string   `json:"category"`
	Tags                            []string `json:"tags"`
	AutoSync                        bool     `json:"auto_sync"`
	SyncIntervalSeconds             int      `json:"sync_interval_seconds"`
	InactiveSyncIntervalSeconds     int      `json:"inactive_sync_interval_seconds"`
	DisconnectedSyncIntervalSeconds int      `json:"disconnected_sync_interval_seconds"`
}

// NetworkConfig 描述全部出站 HTTP 请求使用的代理方式。
type NetworkConfig struct {
	Mode     string `json:"mode"`
	ProxyURL string `json:"proxy_url"`
	NoProxy  string `json:"no_proxy"`
}

// VideoThumbnailConfig 描述按需视频缩略图使用的 FFmpeg 可执行文件。
type VideoThumbnailConfig struct {
	FFmpegPath string `json:"ffmpeg_path"`
}

func Default() Config {
	return Config{
		Server: ServerConfig{
			Host: DefaultHost,
			Port: DefaultPort,
		},
		Storage: StorageConfig{
			Path: DefaultStoragePath,
			SQLite: SQLiteConfig{
				BusyTimeoutMillis: defaultSQLiteBusyTimeoutMillis,
				MaxOpenConns:      defaultSQLiteMaxOpenConnections,
				CacheKiB:          defaultSQLiteCacheKiB,
				MmapBytes:         defaultSQLiteMmapBytes,
				Synchronous:       "NORMAL",
			},
		},
		SitesDir: filepath.ToSlash(filepath.Join("sites", "html")),
		Logging: LoggingConfig{
			Level: "info",
		},
		QBittorrent: QBittorrentConfig{
			AuthMode:                        "uid",
			Tags:                            []string{},
			AutoSync:                        true,
			SyncIntervalSeconds:             defaultQBSyncIntervalSeconds,
			InactiveSyncIntervalSeconds:     defaultQBInactiveSyncIntervalSeconds,
			DisconnectedSyncIntervalSeconds: defaultQBDisconnectedSyncIntervalSeconds,
		},
		Network: NetworkConfig{Mode: network.ProxyModeSystem, NoProxy: network.DefaultNoProxy},
	}
}

func Load(path string) (Config, error) {
	cfg := Default()
	if strings.TrimSpace(path) == "" {
		return cfg, cfg.Validate()
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	applyDefaults(&cfg)
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	cfg.RuntimeConfigPath = path
	return cfg, nil
}

// SaveQBittorrentConfigFile 仅替换 JSON 中的 qB 非敏感配置，并保留其他顶层配置。
func SaveQBittorrentConfigFile(path string, cfg QBittorrentConfig) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("runtime config path is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read runtime config: %w", err)
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(data, &document); err != nil {
		return fmt.Errorf("parse runtime config: %w", err)
	}
	cfg.APIKey = ""
	cfg.Password = ""
	qbData, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("encode qbittorrent config: %w", err)
	}
	document["qbittorrent"] = qbData
	output, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return fmt.Errorf("encode runtime config: %w", err)
	}
	output = append(output, '\n')
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("inspect runtime config: %w", err)
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".config.json.*")
	if err != nil {
		return fmt.Errorf("create temporary runtime config: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(info.Mode().Perm()); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("set runtime config permissions: %w", err)
	}
	if _, err := temporary.Write(output); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("write runtime config: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("sync runtime config: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close runtime config: %w", err)
	}
	if err := os.Rename(temporaryPath, path); err == nil {
		return nil
	}
	if err := os.WriteFile(path, output, info.Mode().Perm()); err != nil {
		return fmt.Errorf("replace runtime config: %w", err)
	}
	return nil
}

func applyDefaults(cfg *Config) {
	if cfg.Server.Host == "" {
		cfg.Server.Host = DefaultHost
	}
	if cfg.Server.Port == 0 {
		cfg.Server.Port = DefaultPort
	}
	if cfg.Storage.Path == "" {
		cfg.Storage.Path = DefaultStoragePath
	}
	cfg.VideoThumbnail.FFmpegPath = strings.TrimSpace(cfg.VideoThumbnail.FFmpegPath)
	if cfg.Storage.SQLite.BusyTimeoutMillis <= 0 {
		cfg.Storage.SQLite.BusyTimeoutMillis = defaultSQLiteBusyTimeoutMillis
	}
	if cfg.Storage.SQLite.MaxOpenConns <= 0 {
		cfg.Storage.SQLite.MaxOpenConns = defaultSQLiteMaxOpenConnections
	}
	if cfg.Storage.SQLite.CacheKiB <= 0 {
		cfg.Storage.SQLite.CacheKiB = defaultSQLiteCacheKiB
	}
	if cfg.Storage.SQLite.MmapBytes < 0 {
		cfg.Storage.SQLite.MmapBytes = defaultSQLiteMmapBytes
	}
	if strings.TrimSpace(cfg.Storage.SQLite.Synchronous) == "" {
		cfg.Storage.SQLite.Synchronous = "NORMAL"
	}
	cfg.Storage.SQLite.Synchronous = strings.ToUpper(strings.TrimSpace(cfg.Storage.SQLite.Synchronous))
	if strings.TrimSpace(cfg.SitesDir) == "" {
		cfg.SitesDir = filepath.ToSlash(filepath.Join("sites", "html"))
	}
	if strings.TrimSpace(cfg.Logging.Level) == "" {
		cfg.Logging.Level = "info"
	}
	cfg.Network.Mode = network.NormalizeProxyMode(cfg.Network.Mode)
	if strings.TrimSpace(cfg.Network.NoProxy) == "" {
		cfg.Network.NoProxy = network.DefaultNoProxy
	} else {
		cfg.Network.NoProxy = network.NormalizeNoProxyLines(cfg.Network.NoProxy)
	}
	if cfg.QBittorrent.Tags == nil {
		cfg.QBittorrent.Tags = []string{}
	}
	if strings.TrimSpace(cfg.QBittorrent.AuthMode) == "" {
		cfg.QBittorrent.AuthMode = "uid"
	}
	if cfg.QBittorrent.Username == "" && cfg.QBittorrent.UserID != "" {
		cfg.QBittorrent.Username = cfg.QBittorrent.UserID
	}
	if cfg.QBittorrent.UserID == "" && cfg.QBittorrent.Username != "" {
		cfg.QBittorrent.UserID = cfg.QBittorrent.Username
	}
	cfg.QBittorrent = NormalizeQBittorrentConfig(cfg.QBittorrent)
}

// NormalizeQBittorrentConfig 补齐并约束 qB 前端增量同步设置。
func NormalizeQBittorrentConfig(cfg QBittorrentConfig) QBittorrentConfig {
	legacy := cfg.SyncIntervalSeconds <= 0 && cfg.InactiveSyncIntervalSeconds <= 0 && cfg.DisconnectedSyncIntervalSeconds <= 0
	if legacy {
		cfg.AutoSync = true
	}
	if cfg.SyncIntervalSeconds <= 0 {
		cfg.SyncIntervalSeconds = defaultQBSyncIntervalSeconds
	}
	if cfg.InactiveSyncIntervalSeconds <= 0 {
		cfg.InactiveSyncIntervalSeconds = defaultQBInactiveSyncIntervalSeconds
	}
	if cfg.DisconnectedSyncIntervalSeconds <= 0 {
		cfg.DisconnectedSyncIntervalSeconds = defaultQBDisconnectedSyncIntervalSeconds
	}
	cfg.SyncIntervalSeconds = min(max(cfg.SyncIntervalSeconds, minQBSyncIntervalSeconds), maxQBSyncIntervalSeconds)
	cfg.InactiveSyncIntervalSeconds = min(max(cfg.InactiveSyncIntervalSeconds, minQBInactiveSyncIntervalSeconds), maxQBInactiveSyncIntervalSeconds)
	cfg.DisconnectedSyncIntervalSeconds = min(max(cfg.DisconnectedSyncIntervalSeconds, minQBDisconnectedSyncIntervalSeconds), maxQBDisconnectedSyncIntervalSeconds)
	return cfg
}

func (cfg Config) Validate() error {
	if cfg.Server.Port < 1 || cfg.Server.Port > 65535 {
		return fmt.Errorf("server.port must be between 1 and 65535")
	}
	if strings.TrimSpace(cfg.Server.Host) == "" {
		return errors.New("server.host is required")
	}
	if strings.TrimSpace(cfg.Storage.Path) == "" {
		return errors.New("storage.path is required")
	}
	if cfg.Storage.SQLite.BusyTimeoutMillis < 1 || cfg.Storage.SQLite.BusyTimeoutMillis > 120_000 {
		return errors.New("storage.sqlite.busy_timeout_millis must be between 1 and 120000")
	}
	if cfg.Storage.SQLite.MaxOpenConns < 1 || cfg.Storage.SQLite.MaxOpenConns > 32 {
		return errors.New("storage.sqlite.max_open_conns must be between 1 and 32")
	}
	if cfg.Storage.SQLite.CacheKiB < 1024 || cfg.Storage.SQLite.CacheKiB > 262_144 {
		return errors.New("storage.sqlite.cache_kib must be between 1024 and 262144")
	}
	if cfg.Storage.SQLite.MmapBytes < 0 || cfg.Storage.SQLite.MmapBytes > 1<<30 {
		return errors.New("storage.sqlite.mmap_bytes must be between 0 and 1073741824")
	}
	switch strings.ToUpper(strings.TrimSpace(cfg.Storage.SQLite.Synchronous)) {
	case "NORMAL", "FULL", "EXTRA":
	default:
		return errors.New("storage.sqlite.synchronous must be NORMAL, FULL, or EXTRA")
	}
	if cfg.Auth.Enabled {
		if strings.TrimSpace(cfg.Auth.Username) == "" {
			return errors.New("auth.username is required when auth.enabled is true")
		}
		if strings.TrimSpace(cfg.Auth.Password) == "" {
			return errors.New("auth.password is required when auth.enabled is true")
		}
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Logging.Level)) {
	case "debug", "info", "warn", "warning", "error":
	default:
		return fmt.Errorf("logging.level must be debug, info, warn, or error")
	}

	if cfg.QBittorrent.URL != "" {
		if _, err := url.ParseRequestURI(cfg.QBittorrent.URL); err != nil {
			return fmt.Errorf("qbittorrent.url is invalid: %w", err)
		}
	}
	switch strings.ToLower(strings.TrimSpace(cfg.QBittorrent.AuthMode)) {
	case "", "uid", "api_key":
	default:
		return fmt.Errorf("qbittorrent.auth_mode must be uid or api_key")
	}
	if err := network.ValidateProxyConfig(cfg.Network.Mode, cfg.Network.ProxyURL); err != nil {
		return err
	}

	return nil
}

func (cfg Config) Address() string {
	return fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port)
}
