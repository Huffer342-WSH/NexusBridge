package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"nexusbridge/internal/core"
)

// handleTorrents 校验站点和 qB 筛选条件并返回种子分页。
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

// serveCover 为站点和 qB 封面设置缓存策略并发送图片。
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

// handlePreviewTorrentDownload 返回手动下载前的原始标题与文件清单。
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
