package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"

	"github.com/go-chi/chi/v5"

	"nexusbridge/internal/core"
	"nexusbridge/internal/mihomo"
)

// readMihomoRequest 限制自定义模板请求，避免解码错误回显敏感字段。
func readMihomoRequest(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, errors.New("Mihomo 请求格式无效或过大"))
		return false
	}
	return true
}

// mihomoResult 对仅改变状态的请求返回空响应，由客户端重新读取实例。
func mihomoResult(w http.ResponseWriter, status int, value any, err error) {
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	writeJSON(w, status, value)
}

func instanceID(r *http.Request) string { return chi.URLParam(r, "instance_id") }

// handleListMihomoInstances 返回连接列表和新建本地实例时的路径建议，不自动接管。
func (s *Server) handleListMihomoInstances(w http.ResponseWriter, r *http.Request) {
	dir, err := mihomo.DefaultConfigDir()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	list, err := s.settings.ListMihomoInstances(r.Context())
	mihomoResult(w, http.StatusOK, map[string]any{
		"default_config_dir": dir, "default_config_path": filepath.Join(dir, "config.yaml"), "instances": list,
	}, err)
}

// handleGetMihomoInstance 返回已绑定文件和控制器的独立状态。
func (s *Server) handleGetMihomoInstance(w http.ResponseWriter, r *http.Request) {
	v, err := s.settings.GetMihomoInstance(r.Context(), instanceID(r))
	mihomoResult(w, http.StatusOK, v, err)
}

// handleSaveMihomoInstance 新建或替换连接信息，密钥通过独立接口授权。
func (s *Server) handleSaveMihomoInstance(w http.ResponseWriter, r *http.Request) {
	var in core.MihomoConnection
	if !readMihomoRequest(w, r, &in) {
		return
	}
	v, err := s.settings.SaveMihomoInstance(r.Context(), instanceID(r), in)
	status := http.StatusOK
	if r.Method == http.MethodPost {
		status = http.StatusCreated
	}
	mihomoResult(w, status, v, err)
}

// handleDeleteMihomoInstance 移除只读连接。
func (s *Server) handleDeleteMihomoInstance(w http.ResponseWriter, r *http.Request) {
	mihomoResult(w, http.StatusNoContent, nil, s.settings.DeleteMihomoInstance(r.Context(), instanceID(r)))
}

// handleProbeMihomo 探测指定地址或从已保存实例识别控制器。
func (s *Server) handleProbeMihomo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID      string `json:"instance_id"`
		Address string `json:"address"`
	}
	if !readMihomoRequest(w, r, &in) {
		return
	}
	v, err := s.settings.ProbeMihomo(r.Context(), in.ID, in.Address)
	mihomoResult(w, http.StatusOK, v, err)
}

// handleAuthorizeMihomo 要求客户端显式确认控制器地址。
func (s *Server) handleAuthorizeMihomo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Address string `json:"address"`
		Secret  string `json:"secret"`
	}
	if !readMihomoRequest(w, r, &in) {
		return
	}
	if in.Secret == "" {
		writeError(w, http.StatusBadRequest, errors.New("请输入控制器密钥"))
		return
	}
	mihomoResult(w, http.StatusNoContent, nil, s.settings.AuthorizeMihomo(r.Context(), instanceID(r), in.Address, in.Secret))
}

// handlePreviewMihomo 仅返回脱敏的迁移决定与影响范围。
func (s *Server) handlePreviewMihomo(w http.ResponseWriter, r *http.Request) {
	var in core.MihomoPlan
	if !readMihomoRequest(w, r, &in) {
		return
	}
	v, err := s.settings.PreviewMihomo(r.Context(), instanceID(r), in)
	mihomoResult(w, http.StatusOK, v, err)
}

// handleConfirmMihomo 只接受预览动作与一次性令牌。
func (s *Server) handleConfirmMihomo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string `json:"action"`
		Token  string `json:"token"`
	}
	if !readMihomoRequest(w, r, &in) {
		return
	}
	v, err := s.settings.ConfirmMihomo(r.Context(), instanceID(r), in.Action, in.Token)
	mihomoResult(w, http.StatusOK, v, err)
}

// handleCancelMihomo 幂等作废令牌，不触碰配置。
func (s *Server) handleCancelMihomo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if !readMihomoRequest(w, r, &in) {
		return
	}
	if in.Token == "" {
		writeError(w, http.StatusBadRequest, errors.New("请提供预览令牌"))
		return
	}
	s.settings.CancelMihomoPreview(instanceID(r), in.Token)
	w.WriteHeader(http.StatusNoContent)
}

// handleCreateMihomoProvider 按已确认的模板新增订阅。
func (s *Server) handleCreateMihomoProvider(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
		URL  string `json:"url"`
	}
	if !readMihomoRequest(w, r, &in) {
		return
	}
	err := s.settings.AddInstanceMihomoProvider(r.Context(), instanceID(r), in.Name, in.Kind, in.URL)
	mihomoResult(w, http.StatusNoContent, nil, err)
}

// handleUpdateMihomoProvider 按完整名称改址，空地址保留旧值。
func (s *Server) handleUpdateMihomoProvider(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	if !readMihomoRequest(w, r, &in) {
		return
	}
	err := s.settings.UpdateMihomoProviderURL(r.Context(), instanceID(r), in.Name, in.URL)
	mihomoResult(w, http.StatusNoContent, nil, err)
}

// handleRefreshMihomoProvider 只更新一个运行中的订阅。
func (s *Server) handleRefreshMihomoProvider(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !readMihomoRequest(w, r, &in) {
		return
	}
	v, err := s.settings.RefreshMihomoProvider(r.Context(), instanceID(r), in.Name)
	mihomoResult(w, http.StatusOK, v, err)
}

// handleRecoverMihomo 请求重载并核实冻结版本。
func (s *Server) handleRecoverMihomo(w http.ResponseWriter, r *http.Request) {
	mihomoResult(w, http.StatusNoContent, nil, s.settings.RecoverMihomo(r.Context(), instanceID(r)))
}
