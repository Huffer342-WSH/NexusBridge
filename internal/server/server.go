package server

import (
	"context"
	"io/fs"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"nexusbridge/internal/config"
	"nexusbridge/internal/core"
	"nexusbridge/internal/mihomo"
)

type Server struct {
	cfg            config.Config
	sites          core.SiteService
	torrents       core.TorrentService
	playback       core.PlaybackService
	mediaLibraries core.MediaLibraryService
	series         core.SeriesService
	fetcher        core.FetchService
	qb             core.QBService
	qbCatalog      core.QBCatalogService
	recovery       core.RecoveryService
	settings       settingsService
	static         string
	staticFS       fs.FS
}

type settingsService interface {
	ListMihomoInstances(context.Context) ([]core.MihomoInstance, error)
	GetMihomoInstance(context.Context, string) (core.MihomoDetail, error)
	SaveMihomoInstance(context.Context, string, core.MihomoConnection) (core.MihomoInstance, error)
	DeleteMihomoInstance(context.Context, string) error
	ProbeMihomo(context.Context, string, string) (mihomo.ProbeResult, error)
	AuthorizeMihomo(context.Context, string, string, string) error
	PreviewMihomo(context.Context, string, core.MihomoPlan) (core.MihomoPreview, error)
	ConfirmMihomo(context.Context, string, string, string) (core.MihomoInstance, error)
	CancelMihomoPreview(string, string)
	AddInstanceMihomoProvider(context.Context, string, string, string, string) error
	UpdateMihomoProviderURL(context.Context, string, string, string) error
	RefreshMihomoProvider(context.Context, string, string) (mihomo.Provider, error)
	RecoverMihomo(context.Context, string) error
	GetQBittorrentConfig(ctx context.Context) config.QBittorrentConfig
	SaveQBittorrentConfig(ctx context.Context, cfg config.QBittorrentConfig) (config.QBittorrentConfig, error)
	GetNetworkConfig(ctx context.Context) config.NetworkConfig
	SaveNetworkConfig(ctx context.Context, cfg config.NetworkConfig) (config.NetworkConfig, error)
	GetMihomoSettings(ctx context.Context, configDir string) (mihomo.Settings, error)
	SaveMihomoConfigDir(ctx context.Context, configDir string) (mihomo.Settings, error)
	AddMihomoProvider(ctx context.Context, request mihomo.AddProviderRequest) (mihomo.Settings, error)
}

type application interface {
	core.SiteService
	core.TorrentService
	core.PlaybackService
	core.MediaLibraryService
	core.SeriesService
	core.FetchService
	core.QBService
	core.QBCatalogService
	core.RecoveryService
	settingsService
}

// New 创建使用本地 WebUI 目录的 HTTP 服务。
func New(cfg config.Config, app application, staticDir string) *Server {
	return newServer(cfg, app, staticDir, nil)
}

// NewWithAssets 创建使用嵌入 WebUI 文件系统的 HTTP 服务。
func NewWithAssets(cfg config.Config, app application, assets fs.FS) *Server {
	return newServer(cfg, app, "", assets)
}

// newServer 组装共享业务服务与可选静态资源来源。
func newServer(cfg config.Config, app application, staticDir string, assets fs.FS) *Server {
	return &Server{
		cfg:            cfg,
		sites:          app,
		torrents:       app,
		playback:       app,
		mediaLibraries: app,
		series:         app,
		fetcher:        app,
		qb:             app,
		qbCatalog:      app,
		recovery:       app,
		settings:       app,
		static:         staticDir,
		staticFS:       assets,
	}
}

// Handler 返回包含 API 和 WebUI 回退路由的 HTTP handler。
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Get("/api/health", s.handleHealth)
	r.Get("/api/logs", s.handleLogs)
	r.Get("/api/logs/stream", s.handleLogStream)
	r.Get("/api/session", s.handleSession)
	r.Post("/api/session/login", s.handleLogin)
	r.Get("/api/sites", s.handleSites)
	r.Get("/api/sites/{site_id}/media-filter-options", s.handleMediaFilterOptions)
	r.Get("/api/sites/{site_id}/credential", s.handleGetSiteCredential)
	r.Post("/api/sites/{site_id}/credential", s.handleSaveSiteCredential)
	r.Get("/api/sites/{site_id}/attendance", s.handleGetSiteAttendance)
	r.Post("/api/sites/{site_id}/attendance", s.handleSaveSiteAttendance)
	r.Get("/api/torrents", s.handleTorrents)
	r.Get("/api/videos", s.handleVideos)
	r.Get("/api/torrents/{site_id}/{torrent_id}/cover", s.handleTorrentCover)
	r.Get("/api/torrents/{site_id}/{torrent_id}/playback", s.handleTorrentPlayback)
	r.Get("/api/media-libraries", s.handleMediaLibraries)
	r.Post("/api/media-libraries", s.handleCreateMediaLibrary)
	r.Get("/api/media-libraries/{library_id}", s.handleGetMediaLibrary)
	r.Put("/api/media-libraries/{library_id}", s.handleUpdateMediaLibrary)
	r.Delete("/api/media-libraries/{library_id}", s.handleDeleteMediaLibrary)
	r.Post("/api/media-libraries/{library_id}/scan", s.handleScanMediaLibrary)
	r.Get("/api/settings/media-libraries", s.handleGetSubtitleScanSettings)
	r.Put("/api/settings/media-libraries", s.handleSaveSubtitleScanSettings)
	r.Get("/api/series", s.handleSeries)
	r.Post("/api/series", s.handleCreateSeries)
	r.Get("/api/series/{series_id}", s.handleGetSeries)
	r.Put("/api/series/{series_id}", s.handleUpdateSeries)
	r.Delete("/api/series/{series_id}", s.handleDeleteSeries)
	r.Post("/api/series/{series_id}/scan", s.handleScanSeries)
	r.Post("/api/series/{series_id}/selection", s.handleSelectSeriesVideo)
	r.Get("/api/series/{series_id}/playback", s.handleSeriesPlayback)
	r.Get("/api/playback/torrents", s.handlePlaybackTorrents)
	r.Get("/api/playback/qb/{hash}", s.handleQBPlayback)
	r.Get("/api/playback/file", s.handleFilePlayback)
	r.Put("/api/playback/external-subtitle", s.handleSavePlaybackExternalSubtitle)
	r.Delete("/api/playback/external-subtitle", s.handleDeletePlaybackExternalSubtitle)
	r.Get("/api/playback/external-subtitle", s.handlePlaybackExternalSubtitle)
	r.Get("/api/torrents/{site_id}/{torrent_id}/media/{file_index}", s.handleTorrentMedia)
	r.Head("/api/torrents/{site_id}/{torrent_id}/media/{file_index}", s.handleTorrentMedia)
	r.Get("/api/torrents/{site_id}/{torrent_id}/media/{file_index}/thumbnail", s.handleTorrentVideoThumbnail)
	r.Get("/api/torrents/{site_id}/{torrent_id}/media/{file_index}/subtitles/{track_id}", s.handleTorrentSubtitle)
	r.Get("/api/playback/qb/{hash}/media/{file_index}", s.handleQBMedia)
	r.Head("/api/playback/qb/{hash}/media/{file_index}", s.handleQBMedia)
	r.Get("/api/playback/qb/{hash}/media/{file_index}/thumbnail", s.handleQBVideoThumbnail)
	r.Get("/api/playback/qb/{hash}/media/{file_index}/subtitles/{track_id}", s.handleQBSubtitle)
	r.Get("/api/playback/file/media", s.handleFileMedia)
	r.Head("/api/playback/file/media", s.handleFileMedia)
	r.Get("/api/playback/file/thumbnail", s.handleFileVideoThumbnail)
	r.Get("/api/playback/file/subtitles/{track_id}", s.handleFileSubtitle)
	r.Get("/api/torrents/{site_id}/{torrent_id}/qb-status", s.handleTorrentQBStatus)
	r.Post("/api/torrents/{site_id}/{torrent_id}/qb-control", s.handleTorrentQBControl)
	r.Delete("/api/qb/torrents/{hash}", s.handleDeleteQBTorrent)
	r.Get("/api/qb/torrents/{hash}/cover", s.handleQBCover)
	r.Get("/api/qb/torrents/{hash}/files", s.handleQBFiles)
	r.Post("/api/qb/torrents/{hash}/files", s.handleQBFiles)
	r.Post("/api/qb/torrents/{hash}/manage", s.handleManageQBTorrent)
	r.Post("/api/sites/{site_id}/fetch", s.handleFetchSite)
	r.Get("/api/site-fetch-jobs", s.handleSiteFetchJobs)
	r.Post("/api/torrents/{site_id}/{torrent_id}/download/preview", s.handlePreviewTorrentDownload)
	r.Post("/api/torrents/{site_id}/{torrent_id}/download", s.handleSendTorrentDownload)
	r.Get("/api/sites/{site_id}/schedule", s.handleGetSiteSchedule)
	r.Post("/api/sites/{site_id}/schedule", s.handleSaveSiteSchedule)
	r.Get("/api/settings/qbittorrent", s.handleGetQBittorrent)
	r.Post("/api/settings/qbittorrent", s.handleSaveQBittorrent)
	r.Get("/api/settings/network", s.handleGetNetwork)
	r.Post("/api/settings/network", s.handleSaveNetwork)
	r.Get("/api/settings/fetch", s.handleGetFetchSettings)
	r.Post("/api/settings/fetch", s.handleSaveFetchSettings)
	r.Get("/api/settings/mihomo", s.handleGetMihomo)
	r.Post("/api/settings/mihomo/directory", s.handleSaveMihomoDirectory)
	r.Post("/api/settings/mihomo/providers", s.handleAddMihomoProvider)
	r.Get("/api/settings/mihomo/instances", s.handleListMihomoInstances)
	r.Post("/api/settings/mihomo/instances", s.handleSaveMihomoInstance)
	r.Post("/api/settings/mihomo/instances/probe", s.handleProbeMihomo)
	r.Get("/api/settings/mihomo/instances/{instance_id}", s.handleGetMihomoInstance)
	r.Put("/api/settings/mihomo/instances/{instance_id}", s.handleSaveMihomoInstance)
	r.Delete("/api/settings/mihomo/instances/{instance_id}", s.handleDeleteMihomoInstance)
	r.Post("/api/settings/mihomo/instances/{instance_id}/authorize", s.handleAuthorizeMihomo)
	r.Post("/api/settings/mihomo/instances/{instance_id}/preview", s.handlePreviewMihomo)
	r.Post("/api/settings/mihomo/instances/{instance_id}/confirm", s.handleConfirmMihomo)
	r.Post("/api/settings/mihomo/instances/{instance_id}/cancel", s.handleCancelMihomo)
	r.Post("/api/settings/mihomo/instances/{instance_id}/providers", s.handleCreateMihomoProvider)
	r.Put("/api/settings/mihomo/instances/{instance_id}/providers", s.handleUpdateMihomoProvider)
	r.Post("/api/settings/mihomo/instances/{instance_id}/providers/refresh", s.handleRefreshMihomoProvider)
	r.Post("/api/settings/mihomo/instances/{instance_id}/recover", s.handleRecoverMihomo)
	r.Post("/api/qb/sync", s.handleQBSync)
	r.Get("/api/qb/poll", s.handleQBPoll)
	r.Get("/api/qb/categories", s.handleQBCategories)
	r.Post("/api/qb/categories", s.handleCreateQBCategory)
	r.Get("/api/qb/tags", s.handleQBTags)
	r.Post("/api/qb/tags", s.handleCreateQBTags)
	r.Post("/api/files/browse", s.handleBrowseFiles)
	r.Get("/api/files/favorites", s.handleListFileFavorites)
	r.Put("/api/files/favorites", s.handleSaveFileFavorites)
	r.Post("/api/qb/recovery/preview", s.handlePreviewRecovery)
	r.Post("/api/qb/recovery", s.handleRecoverFolder)
	r.Post("/api/qb/recovery/{hash}/action", s.handleRecoveryAction)
	r.Post("/api/qb/recovery/scan", s.handleScanRecoveryCandidates)
	r.Post("/api/qb/recovery/batch", s.handleRecoverFolders)
	r.Get("/api/qb/recovery/index", s.handleTorrentSizeIndexStatus)
	r.Post("/api/qb/recovery/index/rebuild", s.handleRebuildTorrentSizeIndex)

	// 仅页面路径回退到 WebUI，未知接口必须返回 404。
	r.HandleFunc("/api/*", http.NotFound)
	r.HandleFunc("/api", http.NotFound)

	if s.staticFS != nil {
		r.Handle("/*", spaFSFileServer(s.staticFS))
	} else if s.static != "" && dirExists(s.static) {
		r.Handle("/*", spaFileServer(s.static))
	}

	return r
}

// ListenAndServe 运行 HTTP 服务并在上下文取消时优雅关闭。
func (s *Server) ListenAndServe(ctx context.Context) error {
	httpServer := &http.Server{
		Addr:              s.cfg.Address(),
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdownCtx)
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	}
}
