package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"nexusbridge/internal/core"
)

// handleSites 列出已加载的站点。
func (s *Server) handleSites(w http.ResponseWriter, r *http.Request) {
	sites, err := s.sites.ListSites(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, sites)
}

// handleMediaFilterOptions 返回单站点媒体筛选项。
func (s *Server) handleMediaFilterOptions(w http.ResponseWriter, r *http.Request) {
	options, err := s.sites.MediaFilterOptions(r.Context(), chi.URLParam(r, "site_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, options)
}

// handleGetSiteCredential 返回站点凭据状态。
func (s *Server) handleGetSiteCredential(w http.ResponseWriter, r *http.Request) {
	credential, err := s.sites.GetSiteCredential(r.Context(), chi.URLParam(r, "site_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	credential.Cookie = ""
	writeJSON(w, http.StatusOK, credential)
}

// handleSaveSiteCredential 保存站点 cookie 和 user-agent。
func (s *Server) handleSaveSiteCredential(w http.ResponseWriter, r *http.Request) {
	var credential core.SiteCredential
	if err := json.NewDecoder(r.Body).Decode(&credential); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	credential.SiteID = chi.URLParam(r, "site_id")
	saved, err := s.sites.SaveSiteCredential(r.Context(), credential)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	saved.Cookie = ""
	writeJSON(w, http.StatusOK, saved)
}

// handleGetSiteAttendance 返回站点自动签到配置和最近状态。
func (s *Server) handleGetSiteAttendance(w http.ResponseWriter, r *http.Request) {
	attendance, err := s.sites.GetSiteAttendance(r.Context(), chi.URLParam(r, "site_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, attendance)
}

// handleSaveSiteAttendance 保存站点自动签到配置。
func (s *Server) handleSaveSiteAttendance(w http.ResponseWriter, r *http.Request) {
	var attendance core.SiteAttendance
	if err := json.NewDecoder(r.Body).Decode(&attendance); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	attendance.SiteID = chi.URLParam(r, "site_id")
	saved, err := s.sites.SaveSiteAttendance(r.Context(), attendance)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// handleGetSiteSchedule 返回站点的定时扫描计划。
func (s *Server) handleGetSiteSchedule(w http.ResponseWriter, r *http.Request) {
	schedule, err := s.fetcher.GetSiteSchedule(r.Context(), chi.URLParam(r, "site_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, schedule)
}

// handleSaveSiteSchedule 保存站点的定时扫描计划。
func (s *Server) handleSaveSiteSchedule(w http.ResponseWriter, r *http.Request) {
	var schedule core.SiteSchedule
	if err := json.NewDecoder(r.Body).Decode(&schedule); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	schedule.SiteID = chi.URLParam(r, "site_id")
	saved, err := s.fetcher.SaveSiteSchedule(r.Context(), schedule)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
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
