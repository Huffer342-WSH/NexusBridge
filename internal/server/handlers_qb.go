package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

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

// handleDeleteQBTorrent 删除单个 qB 任务，并显式传递是否同时删除下载文件。
func (s *Server) handleDeleteQBTorrent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DeleteFiles *bool `json:"delete_files"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if body.DeleteFiles == nil {
		writeError(w, http.StatusBadRequest, errors.New("delete_files is required"))
		return
	}
	err := s.torrents.DeleteQBTorrent(r.Context(), chi.URLParam(r, "hash"), *body.DeleteFiles)
	switch {
	case errors.Is(err, core.ErrInvalidQBTorrentHash):
		writeError(w, http.StatusBadRequest, err)
	case errors.Is(err, core.ErrQBTorrentNotFound):
		writeError(w, http.StatusNotFound, err)
	case errors.Is(err, core.ErrQBDeleteFilesBlocked):
		writeError(w, http.StatusConflict, err)
	case err != nil:
		writeError(w, http.StatusBadGateway, err)
	default:
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
	}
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
