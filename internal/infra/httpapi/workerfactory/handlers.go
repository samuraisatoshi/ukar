// Package workerfactoryhttp exposes read-only provider probing, write-only OS
// keyring API key storage, and workspace-scoped factory routing (ADR-016).
package workerfactoryhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/shared"
	domain "github.com/samuraisatoshi/ukar/internal/domain/workerfactory"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ProbePort abstracts live provider readiness inspection (zero raw keys).
type ProbePort interface {
	ProbeAll(ctx context.Context) []domain.FactoryStatus
	ProbeByID(ctx context.Context, id domain.FactoryID) (domain.FactoryStatus, error)
}

// Handlers serves /tools/provider.* endpoints.
type Handlers struct {
	prober  ProbePort
	secrets domain.SecretStorePort
	routing domain.RoutingRepository
}

// NewHandlers constructs Handlers for provider configuration and probes.
func NewHandlers(prober ProbePort, secrets domain.SecretStorePort, routing domain.RoutingRepository) *Handlers {
	return &Handlers{prober: prober, secrets: secrets, routing: routing}
}

// Register attaches the provider routes to mux.
func (h *Handlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /tools/provider.list", h.handleList)
	mux.HandleFunc("POST /tools/provider.configure", h.handleConfigure)
	mux.HandleFunc("POST /tools/provider.test", h.handleTest)
	mux.HandleFunc("POST /tools/provider.revoke", h.handleRevoke)
}

func resolveWS(r *http.Request, bodyWS string) string {
	if ws := strings.TrimSpace(bodyWS); ws != "" {
		return ws
	}
	if ws := strings.TrimSpace(r.Header.Get("X-Ukar-Workspace")); ws != "" {
		return ws
	}
	return strings.TrimSpace(r.URL.Query().Get("workspace_id"))
}

func (h *Handlers) handleList(w http.ResponseWriter, r *http.Request) {
	ws := resolveWS(r, "")
	var providers []domain.FactoryStatus
	if h.prober != nil {
		providers = h.prober.ProbeAll(r.Context())
	}
	if providers == nil {
		providers = []domain.FactoryStatus{}
	}
	routing := domain.RoutingConfig{
		WorkspaceID:    ws,
		DefaultFactory: domain.FactoryNative,
		RoleBindings:   map[string]string{},
	}
	if ws != "" && h.routing != nil {
		if cfg, err := h.routing.Get(r.Context(), ws); err == nil {
			routing = cfg
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"providers": providers,
		"routing":   routing,
	})
}

type configureReq struct {
	WorkspaceID     string            `json:"workspace_id"`
	Factory         string            `json:"factory"`
	APIKey          string            `json:"api_key"`
	DefaultFactory  string            `json:"default_factory"`
	ReviewerFactory string            `json:"reviewer_factory"`
	PreferredAuth   string            `json:"preferred_auth"`
	RoleBindings    map[string]string `json:"role_bindings"`
}

func (h *Handlers) handleConfigure(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	var req configureReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	resp := map[string]any{"ok": true}

	if strings.TrimSpace(req.APIKey) != "" {
		fac := domain.FactoryID(strings.ToLower(strings.TrimSpace(req.Factory)))
		if fac == "" || fac == domain.FactoryNative {
			httputil.WriteError(w, http.StatusBadRequest, "factory is required when storing an API key")
			return
		}
		if h.secrets == nil {
			httputil.WriteError(w, http.StatusServiceUnavailable, "OS keyring store unavailable")
			return
		}
		if err := h.secrets.Set(fac, req.APIKey); err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, fp := domain.MaskFingerprint(req.APIKey)
		resp["factory"] = string(fac)
		resp["key_masked"] = shared.MaskedValue
		resp["key_fingerprint"] = fp
	}

	if req.DefaultFactory != "" || req.ReviewerFactory != "" || req.PreferredAuth != "" || req.RoleBindings != nil {
		ws := resolveWS(r, req.WorkspaceID)
		if ws == "" {
			httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required to update routing")
			return
		}
		if h.routing == nil {
			httputil.WriteError(w, http.StatusServiceUnavailable, "routing repository unavailable")
			return
		}
		cfg, err := h.routing.Get(r.Context(), ws)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		cfg.WorkspaceID = ws
		if req.DefaultFactory != "" {
			cfg.DefaultFactory = domain.FactoryID(strings.ToLower(strings.TrimSpace(req.DefaultFactory)))
		}
		if req.ReviewerFactory != "" {
			cfg.ReviewerFactory = domain.FactoryID(strings.ToLower(strings.TrimSpace(req.ReviewerFactory)))
		}
		if req.PreferredAuth != "" {
			cfg.PreferredAuth = domain.AuthMode(strings.ToLower(strings.TrimSpace(req.PreferredAuth)))
		}
		if req.RoleBindings != nil {
			cfg.RoleBindings = req.RoleBindings
		}
		if err := h.routing.Save(r.Context(), cfg); err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		resp["routing"] = cfg
	}

	httputil.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handlers) handleTest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Factory string `json:"factory"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	fac := domain.FactoryID(strings.ToLower(strings.TrimSpace(req.Factory)))
	if fac == "" {
		httputil.WriteError(w, http.StatusBadRequest, "factory is required")
		return
	}
	if h.prober == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "provider prober unavailable")
		return
	}
	st, err := h.prober.ProbeByID(r.Context(), fac)
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	ok := st.State == domain.StateNative || st.State == domain.StateReadyLocalAuth || st.State == domain.StateReadyAPIKey
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"ok":       ok,
		"provider": st,
	})
}

func (h *Handlers) handleRevoke(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Factory string `json:"factory"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	fac := domain.FactoryID(strings.ToLower(strings.TrimSpace(req.Factory)))
	if fac == "" {
		httputil.WriteError(w, http.StatusBadRequest, "factory is required")
		return
	}
	if h.secrets == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "OS keyring store unavailable")
		return
	}
	if err := h.secrets.Delete(fac); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "factory": string(fac), "revoked": true})
}
