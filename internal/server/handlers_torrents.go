package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"nexusbridge/internal/core"
)

// handleQBFiles 查询或修改指定任务的文件，拒绝未知操作字段。
func (s *Server) handleQBFiles(w http.ResponseWriter, r *http.Request) {
	hash := chi.URLParam(r, "hash")
	var result core.QBFileList
	var err error
	if r.Method == http.MethodGet {
		result, err = s.torrents.QBFiles(r.Context(), hash)
	} else {
		var request core.QBFileRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
			writeError(w, http.StatusBadRequest, fmt.Errorf("无效的文件操作请求"))
			return
		}
		result, err = s.torrents.UpdateQBFiles(r.Context(), hash, request)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleTorrents(w http.ResponseWriter, r *http.Request) {
	offset, err := queryInt(r, "offset", 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	limit, err := queryInt(r, "limit", 50)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if offset < 0 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("offset must not be negative"))
		return
	}
	if limit < 1 || limit > 100 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("limit must be between 1 and 100"))
		return
	}
	includePinned := true
	if raw := strings.TrimSpace(r.URL.Query().Get("include_pinned")); raw != "" {
		includePinned, err = strconv.ParseBool(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("invalid include_pinned: %w", err))
			return
		}
	}
	qbTask := strings.TrimSpace(r.URL.Query().Get("qb_task"))
	if qbTask != "" && qbTask != "present" && qbTask != "absent" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("qb_task must be present or absent"))
		return
	}
	qbProgress := strings.TrimSpace(r.URL.Query().Get("qb_progress"))
	if qbProgress != "" && qbProgress != "complete" && qbProgress != "incomplete" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("qb_progress must be complete or incomplete"))
		return
	}
	if qbProgress != "" && qbTask != "present" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("qb_progress requires qb_task=present"))
		return
	}
	categories, err := mediaFilterQueryValues(r, "category")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	promotions, err := mediaFilterQueryValues(r, "promotion")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	siteCheckboxes, err := mediaCheckboxQueryValues(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	siteID := strings.TrimSpace(r.URL.Query().Get("site_id"))
	if siteID == "" && (len(categories) > 0 || len(siteCheckboxes) > 0 || len(promotions) > 0) {
		writeError(w, http.StatusBadRequest, fmt.Errorf("site checkbox and promotion filters require site_id"))
		return
	}
	page, err := s.torrents.ListTorrentPage(r.Context(), core.TorrentQuery{
		IncludeQBVideos: queryBool(r, "include_qb_videos"),
		SiteID:          siteID,
		Search:          r.URL.Query().Get("q"),
		SortBy:          r.URL.Query().Get("sort_by"),
		SortDirection:   r.URL.Query().Get("sort_direction"),
		QBTask:          qbTask,
		QBProgress:      qbProgress,
		Categories:      categories,
		SiteCheckboxes:  siteCheckboxes,
		Promotions:      promotions,
		Limit:           limit,
		Offset:          offset,
		IncludeQB:       queryBool(r, "include_qb"),
		QBWeakMatch:     queryBool(r, "qb_weak_match"),
		DisablePinning:  !includePinned,
	})
	if err != nil {
		if errors.Is(err, core.ErrInvalidMediaFilter) {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if errors.Is(err, core.ErrQBRuntimeNotReady) {
			writeError(w, http.StatusConflict, err)
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func mediaCheckboxQueryValues(r *http.Request) ([]core.MediaCheckboxFilter, error) {
	rawValues := r.URL.Query()["site_checkbox"]
	if len(rawValues) > 100 {
		return nil, fmt.Errorf("site_checkbox must contain at most 100 values")
	}
	result := make([]core.MediaCheckboxFilter, 0)
	indexes := map[string]int{}
	for _, raw := range rawValues {
		parts := strings.SplitN(strings.TrimSpace(raw), ":", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("site_checkbox values must use group:value")
		}
		name := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])
		if name == "" || value == "" {
			return nil, fmt.Errorf("site_checkbox group and value must not be empty")
		}
		if len([]rune(name)) > 64 || len([]rune(value)) > 128 {
			return nil, fmt.Errorf("site_checkbox group or value is too long")
		}
		key := strings.ToLower(name)
		if index, exists := indexes[key]; exists {
			result[index].Values = append(result[index].Values, value)
			continue
		}
		indexes[key] = len(result)
		result = append(result, core.MediaCheckboxFilter{Name: name, Values: []string{value}})
	}
	return result, nil
}

func mediaFilterQueryValues(r *http.Request, name string) ([]string, error) {
	rawValues := r.URL.Query()[name]
	if len(rawValues) > 100 {
		return nil, fmt.Errorf("%s must contain at most 100 values", name)
	}
	result := make([]string, 0, len(rawValues))
	for _, raw := range rawValues {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if len([]rune(value)) > 128 {
			return nil, fmt.Errorf("%s values must not exceed 128 characters", name)
		}
		result = append(result, value)
	}
	return result, nil
}

// handleTorrentCover 获取站点封面，站点资源不可用时回退到已下载内容。
func (s *Server) handleTorrentCover(w http.ResponseWriter, r *http.Request) {
	cover, err := s.torrents.FetchTorrentCover(r.Context(), chi.URLParam(r, "site_id"), chi.URLParam(r, "torrent_id"), r.URL.Query().Get("image_only") == "true")
	serveCover(w, r, cover, err)
}

// handleQBCover 按任务哈希和可选的视频索引生成封面。
func (s *Server) handleQBCover(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var index *int
	if r.URL.Query().Has("file_index") {
		value, err := strconv.Atoi(r.URL.Query().Get("file_index"))
		if err != nil || value < 0 {
			writeError(w, http.StatusBadRequest, fmt.Errorf("invalid file_index"))
			return
		}
		index = &value
	}
	cover, err := s.torrents.FetchQBCover(r.Context(), chi.URLParam(r, "hash"), index, r.URL.Query().Get("image_only") == "true")
	if errors.Is(err, core.ErrInvalidQBTorrentHash) {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	serveCover(w, r, cover, err)
}

func serveCover(w http.ResponseWriter, r *http.Request, cover core.CoverImage, err error) {
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	var reader io.ReadSeeker
	if len(cover.Data) > 0 {
		reader = bytes.NewReader(cover.Data)
	} else {
		file, err := os.Open(cover.Path)
		if err != nil {
			writeError(w, http.StatusNotFound, err)
			return
		}
		defer file.Close()
		reader = file
	}
	w.Header().Set("Content-Type", cover.ContentType)
	if cover.Local {
		w.Header().Set("Cache-Control", "private, no-cache")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=86400")
	}
	w.Header().Set("ETag", `"`+cover.SHA256+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "cover", cover.ModTime, reader)
}

// handleTorrentPlayback 返回当前种子的实时媒体清单。
func (s *Server) handleTorrentPlayback(w http.ResponseWriter, r *http.Request) {
	result, err := s.playback.GetTorrentPlayback(
		r.Context(),
		chi.URLParam(r, "site_id"),
		chi.URLParam(r, "torrent_id"),
		r.URL.Query().Get("file"),
	)
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleQBPlayback 返回可能没有数据库种子详情的 qB 播放上下文。
func (s *Server) handleQBPlayback(w http.ResponseWriter, r *http.Request) {
	result, err := s.playback.GetQBPlayback(r.Context(), chi.URLParam(r, "hash"), r.URL.Query().Get("file"))
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleFilePlayback 自动识别本机媒体文件的 qB 和数据库种子归属。
func (s *Server) handleFilePlayback(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSpace(r.URL.Query().Get("path")) == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("media file path is required"))
		return
	}
	result, err := s.playback.GetFilePlayback(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handlePlaybackTorrents 返回按发布时间倒序的其他可播放种子。
func (s *Server) handlePlaybackTorrents(w http.ResponseWriter, r *http.Request) {
	limit, err := queryInt(r, "limit", 20)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if limit < 1 || limit > 50 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("limit must be between 1 and 50"))
		return
	}
	items, err := s.playback.ListPlaybackTorrents(
		r.Context(),
		r.URL.Query().Get("exclude_site_id"),
		r.URL.Query().Get("exclude_torrent_id"),
		limit,
	)
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

// handleTorrentMedia 使用 Range 友好的方式返回同机 qB 源文件。
func (s *Server) handleTorrentMedia(w http.ResponseWriter, r *http.Request) {
	fileIndex, ok := playbackFileIndex(w, r)
	if !ok {
		return
	}
	source, err := s.playback.OpenTorrentMedia(r.Context(), chi.URLParam(r, "site_id"), chi.URLParam(r, "torrent_id"), fileIndex)
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	s.servePlaybackSource(w, r, source)
}

// handleQBMedia 按 qB hash 和文件索引传输源媒体。
func (s *Server) handleQBMedia(w http.ResponseWriter, r *http.Request) {
	fileIndex, ok := playbackFileIndex(w, r)
	if !ok {
		return
	}
	source, err := s.playback.OpenQBMedia(r.Context(), chi.URLParam(r, "hash"), fileIndex)
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	s.servePlaybackSource(w, r, source)
}

// handleFileMedia 传输文件管理器选择的本机源媒体。
func (s *Server) handleFileMedia(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSpace(r.URL.Query().Get("path")) == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("media file path is required"))
		return
	}
	source, err := s.playback.OpenFileMedia(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	s.servePlaybackSource(w, r, source)
}

// handleTorrentVideoThumbnail 按需返回数据库种子视频的 JPEG 缩略图。
func (s *Server) handleTorrentVideoThumbnail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fileIndex, ok := playbackFileIndex(w, r)
	if !ok {
		return
	}
	thumbnail, err := s.playback.GetTorrentVideoThumbnail(
		r.Context(),
		chi.URLParam(r, "site_id"),
		chi.URLParam(r, "torrent_id"),
		fileIndex,
	)
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	serveVideoThumbnail(w, r, thumbnail)
}

// handleQBVideoThumbnail 按需返回 qB 视频的 JPEG 缩略图。
func (s *Server) handleQBVideoThumbnail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fileIndex, ok := playbackFileIndex(w, r)
	if !ok {
		return
	}
	thumbnail, err := s.playback.GetQBVideoThumbnail(
		r.Context(),
		chi.URLParam(r, "hash"),
		fileIndex,
	)
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	serveVideoThumbnail(w, r, thumbnail)
}

// handleFileVideoThumbnail 按需返回本机视频的 JPEG 缩略图。
func (s *Server) handleFileVideoThumbnail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if strings.TrimSpace(r.URL.Query().Get("path")) == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("media file path is required"))
		return
	}
	thumbnail, err := s.playback.GetFileVideoThumbnail(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	serveVideoThumbnail(w, r, thumbnail)
}

// handleTorrentSubtitle 导出数据库种子 MKV 文件的内嵌文本字幕。
func (s *Server) handleTorrentSubtitle(w http.ResponseWriter, r *http.Request) {
	fileIndex, ok := playbackFileIndex(w, r)
	if !ok {
		return
	}
	trackID, ok := playbackSubtitleTrackID(w, r)
	if !ok {
		return
	}
	content, err := s.playback.GetTorrentSubtitle(
		r.Context(),
		chi.URLParam(r, "site_id"),
		chi.URLParam(r, "torrent_id"),
		fileIndex,
		trackID,
		r.URL.Query().Get("format"),
	)
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	servePlaybackSubtitle(w, content)
}

// handleQBSubtitle 导出 qB 任务 MKV 文件的内嵌文本字幕。
func (s *Server) handleQBSubtitle(w http.ResponseWriter, r *http.Request) {
	fileIndex, ok := playbackFileIndex(w, r)
	if !ok {
		return
	}
	trackID, ok := playbackSubtitleTrackID(w, r)
	if !ok {
		return
	}
	content, err := s.playback.GetQBSubtitle(
		r.Context(), chi.URLParam(r, "hash"), fileIndex, trackID, r.URL.Query().Get("format"),
	)
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	servePlaybackSubtitle(w, content)
}

// handleFileSubtitle 导出文件管理器 MKV 文件的内嵌文本字幕。
func (s *Server) handleFileSubtitle(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSpace(r.URL.Query().Get("path")) == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("media file path is required"))
		return
	}
	trackID, ok := playbackSubtitleTrackID(w, r)
	if !ok {
		return
	}
	content, err := s.playback.GetFileSubtitle(
		r.Context(), r.URL.Query().Get("path"), trackID, r.URL.Query().Get("format"),
	)
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	servePlaybackSubtitle(w, content)
}

// playbackFileIndex 解析播放源接口共用的 qB 文件索引。
func playbackFileIndex(w http.ResponseWriter, r *http.Request) (int, bool) {
	fileIndex, err := strconv.Atoi(chi.URLParam(r, "file_index"))
	if err != nil || fileIndex < 0 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid media file index"))
		return 0, false
	}
	return fileIndex, true
}

// playbackSubtitleTrackID 解析 MKV 字幕接口共用的轨道 ID。
func playbackSubtitleTrackID(w http.ResponseWriter, r *http.Request) (uint64, bool) {
	trackID, err := strconv.ParseUint(chi.URLParam(r, "track_id"), 10, 64)
	if err != nil || trackID == 0 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid subtitle track id"))
		return 0, false
	}
	return trackID, true
}

// servePlaybackSubtitle 返回 Artplayer 或 JASSUB 可直接加载的持久化字幕产物。
func servePlaybackSubtitle(w http.ResponseWriter, artifact core.PlaybackSubtitleArtifact) {
	contentType := "text/vtt; charset=utf-8"
	fileName := "subtitle.vtt"
	if artifact.Format == "ass" {
		contentType = "text/x-ssa; charset=utf-8"
		fileName = "subtitle.ass"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, fileName))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("ETag", `"`+artifact.ETag+`"`)
	if artifact.Cached {
		w.Header().Set("X-NexusBridge-Subtitle-Cache", "persistent")
	} else {
		w.Header().Set("X-NexusBridge-Subtitle-Cache", "memory")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(artifact.Content)
}

type playbackExternalSubtitleRequest struct {
	VideoPath    string `json:"video_path"`
	SubtitlePath string `json:"subtitle_path"`
}

// handleSavePlaybackExternalSubtitle 保存或替换当前视频的外挂字幕关联。
func (s *Server) handleSavePlaybackExternalSubtitle(w http.ResponseWriter, r *http.Request) {
	var request playbackExternalSubtitleRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.playback.SavePlaybackExternalSubtitle(r.Context(), request.VideoPath, request.SubtitlePath)
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleDeletePlaybackExternalSubtitle 删除关联但保留源字幕文件。
func (s *Server) handleDeletePlaybackExternalSubtitle(w http.ResponseWriter, r *http.Request) {
	if err := s.playback.DeletePlaybackExternalSubtitle(r.Context(), r.URL.Query().Get("path")); err != nil {
		writePlaybackError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handlePlaybackExternalSubtitle 返回当前视频已经关联的外挂字幕产物。
func (s *Server) handlePlaybackExternalSubtitle(w http.ResponseWriter, r *http.Request) {
	content, err := s.playback.GetPlaybackExternalSubtitleArtifact(r.Context(), r.URL.Query().Get("path"), r.URL.Query().Get("format"))
	if err != nil {
		writePlaybackError(w, err)
		return
	}
	servePlaybackSubtitle(w, content)
}

// servePlaybackSource 使用统一响应头和 Range 语义传输已经打开的媒体源。
func (s *Server) servePlaybackSource(w http.ResponseWriter, r *http.Request, source core.PlaybackSource) {
	defer source.File.Close()
	if r.Method == http.MethodGet && r.URL.Query().Has("audio_ms") {
		start, err := strconv.ParseInt(r.URL.Query().Get("audio_ms"), 10, 64)
		if err != nil || start < 0 {
			writeError(w, 400, errors.New("音频起点无效"))
			return
		}
		data, err := s.playback.PlaybackAudio(r.Context(), source, start)
		if err != nil {
			writePlaybackError(w, err)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
		return
	}
	w.Header().Set("Content-Type", source.ContentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": source.Name}))
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, source.Name, source.ModTime, source.File)
}

// serveVideoThumbnail 使用内容指纹条件请求返回持久缓存的 JPEG。
func serveVideoThumbnail(w http.ResponseWriter, r *http.Request, thumbnail core.VideoThumbnail) {
	file, err := os.Open(thumbnail.Path)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		writePlaybackError(w, fmt.Errorf("%w: %v", core.ErrPlaybackUnavailable, err))
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", `"`+thumbnail.ETag+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, filepath.Base(thumbnail.Path), thumbnail.ModTime, file)
}

// writePlaybackError 将播放领域错误映射为稳定的 HTTP 状态码。
func writePlaybackError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, core.ErrPlaybackNotFound):
		writeError(w, http.StatusNotFound, err)
	case errors.Is(err, core.ErrPlaybackNotAdded), errors.Is(err, core.ErrPlaybackNoData):
		writeError(w, http.StatusConflict, err)
	case errors.Is(err, core.ErrPlaybackUnavailable):
		writeError(w, http.StatusServiceUnavailable, err)
	default:
		writeError(w, http.StatusInternalServerError, err)
	}
}

// handleTorrentQBStatus 返回单个本地种子的 qBittorrent 实时状态。
func (s *Server) handleTorrentQBStatus(w http.ResponseWriter, r *http.Request) {
	status, err := s.torrents.GetTorrentQBStatus(
		r.Context(),
		chi.URLParam(r, "site_id"),
		chi.URLParam(r, "torrent_id"),
		queryBool(r, "weak_match"),
	)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// handleTorrentQBControl 暂停或恢复单个本地种子对应的 qB 任务。
func (s *Server) handleTorrentQBControl(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	status, err := s.torrents.ControlTorrentQB(r.Context(), chi.URLParam(r, "site_id"), chi.URLParam(r, "torrent_id"), body.Action)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// handleDeleteQBTorrent 删除单个 qB 任务，并显式传递是否同时删除下载文件。
func (s *Server) handleDeleteQBTorrent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DeleteFiles bool `json:"delete_files"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	err := s.torrents.DeleteQBTorrent(r.Context(), chi.URLParam(r, "hash"), body.DeleteFiles)
	switch {
	case errors.Is(err, core.ErrInvalidQBTorrentHash):
		writeError(w, http.StatusBadRequest, err)
	case errors.Is(err, core.ErrQBTorrentNotFound):
		writeError(w, http.StatusNotFound, err)
	case err != nil:
		writeError(w, http.StatusBadGateway, err)
	default:
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
	}
}

// handleFetchSite 创建后台站点扫描并立即返回持久化任务。
func (s *Server) handleFetchSite(w http.ResponseWriter, r *http.Request) {
	siteID := chi.URLParam(r, "site_id")
	slog.Info("api fetch requested", "site_id", siteID)
	var request core.SiteFetchRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil && err != io.EOF {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	trigger := "manual"
	if r.URL.Query().Get("trigger") == "homepage" {
		trigger = "homepage"
	}
	result, err := s.fetcher.StartSiteFetch(r.Context(), siteID, trigger, request)
	if err != nil {
		slog.Error("api fetch failed", "site_id", siteID, "error", err)
		writeError(w, http.StatusBadRequest, err)
		return
	}
	slog.Info("api fetch accepted", "site_id", siteID, "job_id", result.ID)
	writeJSON(w, http.StatusAccepted, result)
}

// handleSiteFetchJobs 返回最近的持久化站点扫描任务。
func (s *Server) handleSiteFetchJobs(w http.ResponseWriter, r *http.Request) {
	limit, err := queryInt(r, "limit", 100)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	items, err := s.fetcher.ListSiteFetchJobs(r.Context(), r.URL.Query().Get("site_id"), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

// handleManageQBTorrent 提交单个任务的分类或目录变更。
func (s *Server) handleManageQBTorrent(w http.ResponseWriter, r *http.Request) {
	var body core.QBManagementRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	err := s.torrents.ManageQBTorrent(r.Context(), chi.URLParam(r, "hash"), body)
	switch {
	case errors.Is(err, core.ErrInvalidQBTorrentHash), errors.Is(err, core.ErrInvalidQBManagement):
		writeError(w, http.StatusBadRequest, err)
	case errors.Is(err, core.ErrQBTorrentNotFound):
		writeError(w, http.StatusNotFound, err)
	case err != nil:
		writeError(w, http.StatusBadGateway, err)
	default:
		writeJSON(w, http.StatusAccepted, map[string]bool{"accepted": true})
	}
}

// handlePreviewTorrentDownload 返回手动下载前的 原始标题与文件清单。
func (s *Server) handlePreviewTorrentDownload(w http.ResponseWriter, r *http.Request) {
	request := core.ManualDownloadRequest{
		SiteID:    chi.URLParam(r, "site_id"),
		TorrentID: chi.URLParam(r, "torrent_id"),
	}
	preview, err := s.qb.PreviewTorrentDownload(r.Context(), request)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

// handleSendTorrentDownload 发送单个种子到 qBittorrent。
func (s *Server) handleSendTorrentDownload(w http.ResponseWriter, r *http.Request) {
	request := core.ManualDownloadRequest{
		SiteID:    chi.URLParam(r, "site_id"),
		TorrentID: chi.URLParam(r, "torrent_id"),
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil && err != io.EOF {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		request.SiteID = chi.URLParam(r, "site_id")
		request.TorrentID = chi.URLParam(r, "torrent_id")
	}
	result, err := s.qb.SendTorrentDownload(r.Context(), request)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}
