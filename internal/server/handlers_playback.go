package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"nexusbridge/internal/core"
)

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
