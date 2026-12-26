package server

import (
	"errors"
	"net/http"

	"nexusbridge/internal/core"
)

// handleVideos 返回独立视频页的本地文件和来源，不触发目录重扫。
func (s *Server) handleVideos(w http.ResponseWriter, r *http.Request) {
	offset, err := queryInt(r, "offset", 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	limit, err := queryInt(r, "limit", 24)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if limit < 1 {
		writeError(w, http.StatusBadRequest, core.ErrInvalidVideoQuery)
		return
	}
	q := r.URL.Query()
	result, err := s.torrents.ListVideos(r.Context(), core.VideoQuery{
		Source: q.Get("source"), Search: q.Get("q"), Sort: q.Get("sort"), Offset: offset, Limit: limit, Refresh: queryBool(r, "refresh"),
	})
	if err != nil {
		if errors.Is(err, core.ErrInvalidVideoQuery) {
			writeError(w, http.StatusBadRequest, err)
		} else {
			writeError(w, http.StatusInternalServerError, err)
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, result)
}
