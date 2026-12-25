// Package workerfactoryhttp exposes read-only provider probing, write-only OS
// keyring API key storage, and workspace-scoped factory routing (ADR-016).
package workerfactoryhttp

import (
	"context"
	"encoding/json"
	"fmt"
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

var validFactories = map[domain.FactoryID]struct{}{
	domain.FactoryNative:   {},
	domain.FactoryGrok:     {},
	domain.FactoryGemini:   {},
	domain.FactoryClaude:   {},
	domain.FactoryCodex:    {},
	domain.FactoryOpenCode: {},
}

var validAuthModes = map[domain.AuthMode]struct{}{
	"":                       {},
	domain.AuthACPStdio:      {},
	domain.AuthLocalHeadless: {},
	domain.AuthAPIKeySDK:     {},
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

// resolveWS enforces X-Ukar-Workspace precedence and rejects cross-workspace mismatch (403).
func resolveWS(r *http.Request, bodyWS string) (string, error) {
	headerWS := strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	trimmedBody := strings.TrimSpace(bodyWS)
	if headerWS != "" && trimmedBody != "" && !strings.EqualFold(headerWS, trimmedBody) {
		return "", fmt.Errorf("cross-workspace mismatch: body workspace_id %q does not match X-Ukar-Workspace %q", trimmedBody, headerWS)
	}
	if headerWS != "" {
		return headerWS, nil
	}
	if trimmedBody != "" {
		return trimmedBody, nil
	}
	return strings.TrimSpace(r.URL.Query().Get("workspace_id")), nil
}

func isValidFactory(id domain.FactoryID) bool {
	_, ok := validFactories[id]
	return ok
}

func (h *Handlers) handleList(w http.ResponseWriter, r *http.Request) {
	ws, err := resolveWS(r, "")
	if err != nil {
		httputil.WriteError(w, http.StatusForbidden, err.Error())
		return
	}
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
	DefaultFactory  *string           `json:"default_factory"`
	ReviewerFactory *string           `json:"reviewer_factory"`
	PreferredAuth   *string           `json:"preferred_auth"`
	RoleBindings    map[string]string `json:"role_bindings"`
}

func (h *Handlers) handleConfigure(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	var req configureReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	// Validate EVERYTHING before any side effect so partial commits cannot occur.
	hasKey := strings.TrimSpace(req.APIKey) != ""
	var keyFac domain.FactoryID
	if hasKey {
		keyFac = domain.FactoryID(strings.ToLower(strings.TrimSpace(req.Factory)))
		if keyFac == "" || keyFac == domain.FactoryNative || !isValidFactory(keyFac) {
			httputil.WriteError(w, http.StatusBadRequest, "valid non-native factory is required when storing an API key")
			return
		}
		if h.secrets == nil {
			httputil.WriteError(w, http.StatusServiceUnavailable, "OS keyring store unavailable")
			return
		}
	}

	hasRouting := req.DefaultFactory != nil || req.ReviewerFactory != nil || req.PreferredAuth != nil || req.RoleBindings != nil
	var (
		ws  string
		cfg domain.RoutingConfig
	)
	if hasRouting {
		var err error
		ws, err = resolveWS(r, req.WorkspaceID)
		if err != nil {
			httputil.WriteError(w, http.StatusForbidden, err.Error())
			return
		}
		if ws == "" {
			httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required to update routing")
			return
		}
		if h.routing == nil {
			httputil.WriteError(w, http.StatusServiceUnavailable, "routing repository unavailable")
			return
		}
		cfg, err = h.routing.Get(r.Context(), ws)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		cfg.WorkspaceID = ws
		if req.DefaultFactory != nil {
			val := domain.FactoryID(strings.ToLower(strings.TrimSpace(*req.DefaultFactory)))
			if val == "" {
				val = domain.FactoryNative
			}
			if !isValidFactory(val) {
				httputil.WriteError(w, http.StatusBadRequest, "invalid default_factory: "+string(val))
				return
			}
			cfg.DefaultFactory = val
		}
		if req.ReviewerFactory != nil {
			val := domain.FactoryID(strings.ToLower(strings.TrimSpace(*req.ReviewerFactory)))
			if val != "" && !isValidFactory(val) {
				httputil.WriteError(w, http.StatusBadRequest, "invalid reviewer_factory: "+string(val))
				return
			}
			cfg.ReviewerFactory = val
		}
		if req.PreferredAuth != nil {
			val := domain.AuthMode(strings.ToLower(strings.TrimSpace(*req.PreferredAuth)))
			if _, ok := validAuthModes[val]; !ok {
				httputil.WriteError(w, http.StatusBadRequest, "invalid preferred_auth: "+string(val))
				return
			}
			cfg.PreferredAuth = val
		}
		if req.RoleBindings != nil {
			cfg.RoleBindings = req.RoleBindings
		}
	}

	resp := map[string]any{"ok": true}
	if hasKey {
		if err := h.secrets.Set(keyFac, req.APIKey); err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, fp := domain.MaskFingerprint(req.APIKey)
		resp["factory"] = string(keyFac)
		resp["key_masked"] = shared.MaskedValue
		resp["key_fingerprint"] = fp
	}
	if hasRouting {
		if err := h.routing.Save(r.Context(), cfg); err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		resp["routing"] = cfg
	}

	httputil.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handlers) handleTest(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req struct {
		Factory string `json:"factory"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	fac := domain.FactoryID(strings.ToLower(strings.TrimSpace(req.Factory)))
	if fac == "" || !isValidFactory(fac) {
		httputil.WriteError(w, http.StatusBadRequest, "valid factory is required")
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
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req struct {
		Factory string `json:"factory"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	fac := domain.FactoryID(strings.ToLower(strings.TrimSpace(req.Factory)))
	if fac == "" || fac == domain.FactoryNative || !isValidFactory(fac) {
		httputil.WriteError(w, http.StatusBadRequest, "valid non-native factory is required")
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
