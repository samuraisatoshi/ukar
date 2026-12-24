package httpapi

import (
	"context"
	"net/http"

	rbacapp "github.com/samuraisatoshi/ukar/internal/app/rbac"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// APIKeyManager abstracts the persistent MCP API key operations exposed over HTTP.
type APIKeyManager interface {
	Create(ctx context.Context, req rbacapp.CreateAPIKeyRequest) (rbacapp.IssuedAPIKey, error)
	List(ctx context.Context) ([]rbac.APIKey, error)
	Revoke(ctx context.Context, id string) (bool, error)
}

// APIKeyHandlers serves POST /tools/security.api-key-* routes.
type APIKeyHandlers struct {
	svc APIKeyManager
}

// NewAPIKeyHandlers constructs APIKeyHandlers backed by svc.
func NewAPIKeyHandlers(svc APIKeyManager) *APIKeyHandlers {
	return &APIKeyHandlers{svc: svc}
}

// Register mounts the API key management routes on mux.
func (h *APIKeyHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/security.api-key-create", h.handleCreate)
	mux.HandleFunc("POST /tools/security.api-key-list", h.handleList)
	mux.HandleFunc("POST /tools/security.api-key-revoke", h.handleRevoke)
}

func requireAdminAPIKey(w http.ResponseWriter, r *http.Request) bool {
	if claims, ok := APIKeyClaimsFromContext(r.Context()); ok && !claims.IsAdmin {
		httputil.WriteError(w, http.StatusForbidden, "rbac: admin token required for API key management")
		return false
	}
	return true
}

func (h *APIKeyHandlers) handleCreate(w http.ResponseWriter, r *http.Request) {
	if !requireAdminAPIKey(w, r) {
		return
	}
	var req struct {
		Name              string   `json:"name"`
		AllowedWorkspaces []string `json:"allowed_workspaces"`
		AllowedProfiles   []string `json:"allowed_profiles"`
		TTLDays           int      `json:"ttl_days"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	issued, err := h.svc.Create(r.Context(), rbacapp.CreateAPIKeyRequest{
		Name:              req.Name,
		AllowedWorkspaces: req.AllowedWorkspaces,
		AllowedProfiles:   req.AllowedProfiles,
		TTLDays:           req.TTLDays,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"id":                 issued.Record.ID,
		"name":               issued.Record.Name,
		"key_prefix":         issued.Record.KeyPrefix,
		"key":                issued.Key,
		"allowed_workspaces": issued.Record.AllowedWorkspaces,
		"allowed_profiles":   issued.Record.AllowedProfiles,
		"created_at":         issued.Record.CreatedAt,
		"expires_at":         issued.Record.ExpiresAt,
	})
}

func (h *APIKeyHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	if !requireAdminAPIKey(w, r) {
		return
	}
	items, err := h.svc.List(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"count": len(items),
		"items": items,
	})
}

func (h *APIKeyHandlers) handleRevoke(w http.ResponseWriter, r *http.Request) {
	if !requireAdminAPIKey(w, r) {
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	revoked, err := h.svc.Revoke(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !revoked {
		httputil.WriteError(w, http.StatusNotFound, "api key not found or already revoked")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"ack": true,
		"id":  req.ID,
	})
}
