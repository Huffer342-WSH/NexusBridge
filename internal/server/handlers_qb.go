package server

import (
	"encoding/json"
	"net/http"
	"strconv"

	"nexusbridge/internal/core"
)

func (s *Server) handleQBSync(w http.ResponseWriter, r *http.Request) {
	result, err := s.qb.SyncQB(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleQBPoll 使用 qB 增量同步接口刷新媒体状态。
func (s *Server) handleQBPoll(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rid, _ := strconv.Atoi(r.URL.Query().Get("rid"))
	result, err := s.qb.PollQB(r.Context(), rid)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleQBCategories(w http.ResponseWriter, r *http.Request) {
	result, err := s.qbCatalog.GetQBCategories(r.Context(), queryBool(r, "refresh"))
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleCreateQBCategory(w http.ResponseWriter, r *http.Request) {
	var category core.QBCategory
	if err := json.NewDecoder(r.Body).Decode(&category); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.qbCatalog.CreateQBCategory(r.Context(), category)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleQBTags(w http.ResponseWriter, r *http.Request) {
	result, err := s.qbCatalog.GetQBTags(r.Context(), queryBool(r, "refresh"))
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleCreateQBTags(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tags []string `json:"tags"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.qbCatalog.CreateQBTags(r.Context(), body.Tags)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}
