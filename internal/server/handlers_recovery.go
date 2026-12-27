package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"nexusbridge/internal/core"
)

// handleBrowseFiles 返回文件管理器目录内容和 qB 归属。
func (s *Server) handleBrowseFiles(w http.ResponseWriter, r *http.Request) {
	var request core.FileBrowseRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.recovery.BrowseFiles(r.Context(), request)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleListFileFavorites 返回本实例共享的目录收藏。
func (s *Server) handleListFileFavorites(w http.ResponseWriter, r *http.Request) {
	result, err := s.recovery.ListFileFavorites(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleSaveFileFavorites 校验并替换全部目录收藏。
func (s *Server) handleSaveFileFavorites(w http.ResponseWriter, r *http.Request) {
	var req core.SaveFileFavoritesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.recovery.SaveFileFavorites(r.Context(), req)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, core.ErrInvalidFileFavorites) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handlePreviewRecovery 按本地目录结构返回精确 torrent 候选。
func (s *Server) handlePreviewRecovery(w http.ResponseWriter, r *http.Request) {
	var request core.RecoveryPreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.recovery.PreviewRecovery(r.Context(), request)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleRecoverFolder 重新校验指定候选并恢复 qB 任务。
func (s *Server) handleRecoverFolder(w http.ResponseWriter, r *http.Request) {
	var request core.RecoveryRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.recovery.RecoverFolder(r.Context(), request)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}

// handleRecoveryAction 启动或仅移除待人工处理的暂停恢复任务。
func (s *Server) handleRecoveryAction(w http.ResponseWriter, r *http.Request) {
	var request core.RecoveryActionRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.recovery.ControlRecoveryTorrent(r.Context(), chi.URLParam(r, "hash"), request.Action)
	if errors.Is(err, core.ErrRecoveryNotPending) {
		writeError(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleTorrentSizeIndexStatus 返回恢复文件大小索引状态。
func (s *Server) handleTorrentSizeIndexStatus(w http.ResponseWriter, r *http.Request) {
	result, err := s.recovery.GetTorrentSizeIndexStatus(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleRebuildTorrentSizeIndex 手动重建全部已保存 torrent 的大小索引。
func (s *Server) handleRebuildTorrentSizeIndex(w http.ResponseWriter, r *http.Request) {
	result, err := s.recovery.RebuildTorrentSizeIndex(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleScanRecoveryCandidates 递归预览可能丢失的 qB 任务。
func (s *Server) handleScanRecoveryCandidates(w http.ResponseWriter, r *http.Request) {
	var request core.RecoveryScanRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.recovery.ScanRecoveryCandidates(r.Context(), request)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleRecoverFolders 串行执行扫描阶段已经唯一选定的恢复候选。
func (s *Server) handleRecoverFolders(w http.ResponseWriter, r *http.Request) {
	var request core.RecoveryBatchRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.recovery.RecoverFolders(r.Context(), request)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}
