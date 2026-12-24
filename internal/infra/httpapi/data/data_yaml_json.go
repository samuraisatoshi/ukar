package datahttp

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/fileformat"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"github.com/samuraisatoshi/ukar/internal/security"
)

// DataYAMLJSONHandlers exposes data-yaml-get/set and data-json-get/set tools.
// These complement the existing yaml.*/json.* tools with dotPath traversal
// (e.g. "servers.0.host") and uniform secret masking.
type DataYAMLJSONHandlers struct {
	basePath string
	provider WorkspacePathProvider // nil = use basePath via safePath
}

// NewDataYAMLJSONHandlers constructs DataYAMLJSONHandlers using FILE_BASE_PATH.
// Panics if FILE_BASE_PATH is not set (consistent with other file handlers).
func NewDataYAMLJSONHandlers() *DataYAMLJSONHandlers {
	base := os.Getenv("FILE_BASE_PATH")
	if strings.TrimSpace(base) == "" {
		panic("FILE_BASE_PATH environment variable is required")
	}
	return &DataYAMLJSONHandlers{basePath: base}
}

// NewDataYAMLJSONHandlersWithProvider constructs DataYAMLJSONHandlers backed by a
// WorkspacePathProvider. When workspace_id is present the provider resolves the path;
// otherwise the handler returns an error (no FILE_BASE_PATH fallback in this mode).
func NewDataYAMLJSONHandlersWithProvider(p WorkspacePathProvider) *DataYAMLJSONHandlers {
	return &DataYAMLJSONHandlers{provider: p}
}

// Register attaches the 4 data-yaml/json endpoints to mux.
func (h *DataYAMLJSONHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/data-yaml-get", h.handleYAMLGet)
	mux.HandleFunc("POST /tools/data-yaml-set", h.handleYAMLSet)
	mux.HandleFunc("POST /tools/data-json-get", h.handleJSONGet)
	mux.HandleFunc("POST /tools/data-json-set", h.handleJSONSet)
}

// ── DTOs ──────────────────────────────────────────────────────────────────────

type dataGetReq struct {
	WorkspaceID *string `json:"workspace_id,omitempty"`
	FilePath    string  `json:"file_path"`
	Key         string  `json:"key"`
}

type dataSetReq struct {
	WorkspaceID *string `json:"workspace_id,omitempty"`
	FilePath    string  `json:"file_path"`
	Key         string  `json:"key"`
	Value       string  `json:"value"`
}

type dataGetResp struct {
	FilePath string  `json:"file_path"`
	Key      string  `json:"key"`
	Value    *string `json:"value"` // null when key absent
	Masked   bool    `json:"masked,omitempty"`
}

type dataSetResp struct {
	FilePath string `json:"file_path"`
	Key      string `json:"key"`
	Value    string `json:"value"`
	Masked   bool   `json:"masked,omitempty"`
}

// ── helpers ───────────────────────────────────────────────────────────────────

// resolvePath returns the safe absolute path for raw. When the handler has a
// provider and a workspaceID is given, the provider drives path resolution;
// otherwise it falls through to safePath (FILE_BASE_PATH mode).
func (h *DataYAMLJSONHandlers) resolvePath(w http.ResponseWriter, r *http.Request, workspaceID *string, raw string) (string, bool) {
	if h.provider != nil {
		wsID := ""
		if workspaceID != nil {
			wsID = strings.TrimSpace(*workspaceID)
		}
		fp, err := h.provider.Resolve(r.Context(), wsID, raw)
		if err != nil {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			return "", false
		}
		return fp, true
	}
	return h.safePath(w, raw)
}

// safePath resolves raw relative to basePath, rejecting traversal and absolute paths.
func (h *DataYAMLJSONHandlers) safePath(w http.ResponseWriter, raw string) (string, bool) {
	if strings.TrimSpace(raw) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "file_path is required")
		return "", false
	}
	if filepath.IsAbs(raw) {
		httputil.WriteError(w, http.StatusUnprocessableEntity, "PATH_TRAVERSAL_DETECTED: absolute path not allowed")
		return "", false
	}
	if strings.Contains(raw, "..") {
		httputil.WriteError(w, http.StatusUnprocessableEntity, "PATH_TRAVERSAL_DETECTED: path traversal not allowed")
		return "", false
	}
	full := filepath.Join(h.basePath, raw)
	if !strings.HasPrefix(full, h.basePath+string(filepath.Separator)) && full != h.basePath {
		httputil.WriteError(w, http.StatusUnprocessableEntity, "PATH_TRAVERSAL_DETECTED: resolved path escapes base")
		return "", false
	}
	return full, true
}

func requireDataKey(w http.ResponseWriter, key string) bool {
	if strings.TrimSpace(key) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "key is required")
		return false
	}
	return true
}

// ── YAML handlers ─────────────────────────────────────────────────────────────

func (h *DataYAMLJSONHandlers) handleYAMLGet(w http.ResponseWriter, r *http.Request) {
	var req dataGetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.resolvePath(w, r, req.WorkspaceID, req.FilePath)
	if !ok {
		return
	}
	if !requireDataKey(w, req.Key) {
		return
	}
	res, err := fileformat.YAMLGet(fp, req.Key)
	if err != nil {
		if strings.Contains(err.Error(), "YAML_ANCHOR_LIMIT_EXCEEDED") {
			httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	resp := dataGetResp{FilePath: req.FilePath, Key: req.Key}
	if res.Value == "" {
		// key absent — return null value
		resp.Value = nil
	} else {
		masked := security.MaskValue(req.Key, res.Value)
		resp.Value = &masked
		resp.Masked = masked != res.Value
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

func (h *DataYAMLJSONHandlers) handleYAMLSet(w http.ResponseWriter, r *http.Request) {
	var req dataSetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.resolvePath(w, r, req.WorkspaceID, req.FilePath)
	if !ok {
		return
	}
	if !requireDataKey(w, req.Key) {
		return
	}
	_, err := fileformat.YAMLSet(fp, req.Key, req.Value)
	if err != nil {
		if strings.Contains(err.Error(), "YAML_ANCHOR_LIMIT_EXCEEDED") {
			httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	masked := security.MaskValue(req.Key, req.Value)
	httputil.WriteJSON(w, http.StatusOK, dataSetResp{
		FilePath: req.FilePath,
		Key:      req.Key,
		Value:    masked,
		Masked:   masked != req.Value,
	})
}

// ── JSON handlers ─────────────────────────────────────────────────────────────

func (h *DataYAMLJSONHandlers) handleJSONGet(w http.ResponseWriter, r *http.Request) {
	var req dataGetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.resolvePath(w, r, req.WorkspaceID, req.FilePath)
	if !ok {
		return
	}
	if !requireDataKey(w, req.Key) {
		return
	}
	res, err := fileformat.JSONGet(fp, req.Key)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	resp := dataGetResp{FilePath: req.FilePath, Key: req.Key}
	if res.Value == "" {
		resp.Value = nil
	} else {
		masked := security.MaskValue(req.Key, res.Value)
		resp.Value = &masked
		resp.Masked = masked != res.Value
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

func (h *DataYAMLJSONHandlers) handleJSONSet(w http.ResponseWriter, r *http.Request) {
	var req dataSetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.resolvePath(w, r, req.WorkspaceID, req.FilePath)
	if !ok {
		return
	}
	if !requireDataKey(w, req.Key) {
		return
	}
	_, err := fileformat.JSONSet(fp, req.Key, req.Value)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	masked := security.MaskValue(req.Key, req.Value)
	httputil.WriteJSON(w, http.StatusOK, dataSetResp{
		FilePath: req.FilePath,
		Key:      req.Key,
		Value:    masked,
		Masked:   masked != req.Value,
	})
}
