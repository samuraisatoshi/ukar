package syshttp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

func decodeOptionalBody(r *http.Request, dst any) {
	if r.Body == nil {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return
	}
	_ = json.Unmarshal(raw, dst)
}

// AIConfigRolePatch describes one per-role (provider, model) assignment.
type AIConfigRolePatch struct {
	Role     string `json:"role"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Think    *bool  `json:"think,omitempty"`
	NumCtx   int    `json:"num_ctx,omitempty"`
}

// AIConfigBatchRoleReq accepts either a single role assignment or a heterogeneous batch map.
type AIConfigBatchRoleReq struct {
	ConfigPath      string                       `json:"config_path,omitempty"`
	DefaultProvider string                       `json:"default_provider,omitempty"`
	Role            string                       `json:"role,omitempty"`
	Provider        string                       `json:"provider,omitempty"`
	Model           string                       `json:"model,omitempty"`
	Think           *bool                        `json:"think,omitempty"`
	NumCtx          int                          `json:"num_ctx,omitempty"`
	Roles           map[string]AIConfigRolePatch `json:"roles,omitempty"`
}

// AIConfigProviderPatch adds or updates one provider backend (inline api_key is forbidden).
type AIConfigProviderPatch struct {
	ConfigPath   string   `json:"config_path,omitempty"`
	Name         string   `json:"name"`
	Kind         string   `json:"kind"`
	BaseURL      string   `json:"base_url,omitempty"`
	APIKeyEnv    string   `json:"api_key_env,omitempty"`
	APIKey       string   `json:"api_key,omitempty"` // rejected with 400
	Protocol     string   `json:"protocol,omitempty"`
	Command      string   `json:"command,omitempty"`
	Args         []string `json:"args,omitempty"`
	ModelFlag    string   `json:"model_flag,omitempty"`
	SystemFlag   string   `json:"system_flag,omitempty"`
	PromptMode   string   `json:"prompt_mode,omitempty"`
	DefaultModel string   `json:"default_model,omitempty"`
	KeepAlive    string   `json:"keep_alive,omitempty"`
	TimeoutSec   int      `json:"timeout_sec,omitempty"`
}

// AIConfigPort abstracts declarative ai-providers.yaml inspection and mutation
// so syshttp stays decoupled from internal/infra/inference (archtest R3 clean).
type AIConfigPort interface {
	Inspect(ctx context.Context, configPath string) (any, bool, error)
	SetRoles(ctx context.Context, req AIConfigBatchRoleReq) (any, error)
	SetProvider(ctx context.Context, req AIConfigProviderPatch) (any, error)
}

// AIConfigHandlers exposes workspace-free live AI provider/role configuration endpoints.
type AIConfigHandlers struct {
	port AIConfigPort
}

// NewAIConfigHandlers constructs AIConfigHandlers.
func NewAIConfigHandlers(port AIConfigPort) *AIConfigHandlers {
	return &AIConfigHandlers{port: port}
}

// Register attaches the 4 ai-config.* endpoints to mux.
func (h *AIConfigHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/ai-config.get", h.handleGet)
	mux.HandleFunc("POST /tools/ai-config.set-role", h.handleSetRole)
	mux.HandleFunc("POST /tools/ai-config.set-provider", h.handleSetProvider)
	mux.HandleFunc("POST /tools/ai-config.validate", h.handleValidate)
}

func (h *AIConfigHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	if h.port == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "ai-config port not configured")
		return
	}
	var req struct {
		ConfigPath string `json:"config_path,omitempty"`
	}
	decodeOptionalBody(r, &req)
	rep, _, err := h.port.Inspect(r.Context(), req.ConfigPath)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, rep)
}

func (h *AIConfigHandlers) handleValidate(w http.ResponseWriter, r *http.Request) {
	if h.port == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "ai-config port not configured")
		return
	}
	var req struct {
		ConfigPath string `json:"config_path,omitempty"`
	}
	decodeOptionalBody(r, &req)
	rep, _, err := h.port.Inspect(r.Context(), req.ConfigPath)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, rep)
}

func (h *AIConfigHandlers) handleSetRole(w http.ResponseWriter, r *http.Request) {
	if h.port == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "ai-config port not configured")
		return
	}
	var req AIConfigBatchRoleReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Role) == "" && len(req.Roles) == 0 && strings.TrimSpace(req.DefaultProvider) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "provide role+provider+model, roles map, or default_provider")
		return
	}
	rep, err := h.port.SetRoles(r.Context(), req)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, rep)
}

func (h *AIConfigHandlers) handleSetProvider(w http.ResponseWriter, r *http.Request) {
	if h.port == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "ai-config port not configured")
		return
	}
	var req AIConfigProviderPatch
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.APIKey) != "" {
		httputil.WriteError(w, http.StatusBadRequest, "inline api_key is forbidden; use api_key_env and store secrets in ~/.ukar/env (0600)")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Kind) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "name and kind are required")
		return
	}
	rep, err := h.port.SetProvider(r.Context(), req)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, rep)
}
