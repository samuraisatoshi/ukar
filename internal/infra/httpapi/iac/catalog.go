package iachttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/catalog"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ---------------------------------------------------------------------------
// CatalogSvc — local interface satisfied structurally by catalogapp.CatalogService
// ---------------------------------------------------------------------------

// CatalogSvc is the catalog use-case surface consumed by the HTTP layer.
type CatalogSvc interface {
	Register(ctx context.Context, e catalog.CatalogEntry) error
	Get(ctx context.Context, id string) (catalog.CatalogEntry, error)
	GetByKey(ctx context.Context, name string, env catalog.CatalogEnv, service string) (catalog.CatalogEntry, error)
	List(ctx context.Context, f catalog.Filter) ([]catalog.CatalogEntry, error)
	Delete(ctx context.Context, id string) error
	Audit(ctx context.Context) ([]catalog.CatalogEntry, error)
	DependencyMap(ctx context.Context, service string) (string, error)
}

// ---------------------------------------------------------------------------
// CatalogDeps / CatalogHandlers
// ---------------------------------------------------------------------------

// CatalogDeps bundles the dependencies needed by CatalogHandlers.
type CatalogDeps struct {
	// CatalogFactory builds a per-request CatalogSvc scoped to the workspace.
	CatalogFactory  func(ws string) CatalogSvc
	BootWorkspaceID string
}

// CatalogHandlers dispatches POST /tools/iac.catalog-* requests.
type CatalogHandlers struct{ d CatalogDeps }

// NewCatalogHandlers constructs CatalogHandlers from its dependencies.
func NewCatalogHandlers(d CatalogDeps) *CatalogHandlers { return &CatalogHandlers{d: d} }

func (h *CatalogHandlers) svc(r *http.Request) CatalogSvc {
	ws := r.Header.Get("X-Ukar-Workspace")
	if ws == "" {
		ws = h.d.BootWorkspaceID
	}
	return h.d.CatalogFactory(ws)
}

// Register attaches every iac.catalog-* endpoint to mux.
func (h *CatalogHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/iac.catalog-register", h.handleRegister)
	mux.HandleFunc("POST /tools/iac.catalog-list", h.handleList)
	mux.HandleFunc("POST /tools/iac.catalog-get", h.handleGet)
	mux.HandleFunc("POST /tools/iac.catalog-delete", h.handleDelete)
	mux.HandleFunc("POST /tools/iac.catalog-audit", h.handleAudit)
	mux.HandleFunc("POST /tools/iac.catalog-dependency-map", h.handleDependencyMap)
}

// ---------------------------------------------------------------------------
// Error mapping
// ---------------------------------------------------------------------------

// catalogErr maps catalog domain sentinels to HTTP status codes.
func catalogErr(err error) int {
	switch {
	case errors.Is(err, catalog.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, catalog.ErrDuplicateEntry):
		return http.StatusConflict
	case errors.Is(err, catalog.ErrInvalidEntry),
		errors.Is(err, catalog.ErrMissingDescription),
		errors.Is(err, catalog.ErrMissingOwner),
		errors.Is(err, catalog.ErrMissingJustification):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

// ---------------------------------------------------------------------------
// Request / response types
// ---------------------------------------------------------------------------

type catalogRegisterReq struct {
	Type          string `json:"type"`
	Name          string `json:"name"`
	Env           string `json:"env"`
	Service       string `json:"service"`
	Description   string `json:"description"`
	Owner         string `json:"owner"`
	Justification string `json:"justification"`
	Sensitive     bool   `json:"sensitive"`
	Lifecycle     string `json:"lifecycle"`
}

type catalogListReq struct {
	Type      string `json:"type"`
	Env       string `json:"env"`
	Service   string `json:"service"`
	Lifecycle string `json:"lifecycle"`
}

type catalogGetReq struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Env     string `json:"env"`
	Service string `json:"service"`
}

type catalogDeleteReq struct {
	ID string `json:"id"`
}

type catalogDepMapReq struct {
	Service string `json:"service"`
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

// handleRegister creates or updates a catalog entry.
// Returns 422 when the governance invariant is violated (missing description,
// owner, or justification).
func (h *CatalogHandlers) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req catalogRegisterReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	lifecycle := catalog.CatalogLifecycle(req.Lifecycle)
	if lifecycle == "" {
		lifecycle = catalog.LifecycleActive
	}
	e := catalog.CatalogEntry{
		Type:          catalog.CatalogEntryType(req.Type),
		Name:          req.Name,
		Env:           catalog.CatalogEnv(req.Env),
		Service:       req.Service,
		Description:   req.Description,
		Owner:         req.Owner,
		Justification: req.Justification,
		Sensitive:     req.Sensitive,
		Lifecycle:     lifecycle,
	}
	if err := h.svc(r).Register(r.Context(), e); err != nil {
		httputil.WriteError(w, catalogErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true})
}

// handleList returns catalog entries filtered by optional type/env/service/lifecycle.
func (h *CatalogHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req catalogListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	f := catalog.Filter{
		Type:      catalog.CatalogEntryType(req.Type),
		Env:       catalog.CatalogEnv(req.Env),
		Service:   req.Service,
		Lifecycle: catalog.CatalogLifecycle(req.Lifecycle),
	}
	entries, err := h.svc(r).List(r.Context(), f)
	if err != nil {
		httputil.WriteError(w, catalogErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

// handleGet returns a single catalog entry by id or by (name, env, service) key.
func (h *CatalogHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req catalogGetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	svc := h.svc(r)
	var entry catalog.CatalogEntry
	var err error
	if req.ID != "" {
		entry, err = svc.Get(r.Context(), req.ID)
	} else if req.Name != "" && req.Env != "" && req.Service != "" {
		entry, err = svc.GetByKey(r.Context(), req.Name, catalog.CatalogEnv(req.Env), req.Service)
	} else {
		httputil.WriteError(w, http.StatusBadRequest, "id or (name + env + service) is required")
		return
	}
	if err != nil {
		httputil.WriteError(w, catalogErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, entry)
}

// handleDelete removes a catalog entry by id.
func (h *CatalogHandlers) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req catalogDeleteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if err := h.svc(r).Delete(r.Context(), req.ID); err != nil {
		httputil.WriteError(w, catalogErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true})
}

// handleAudit returns deprecated and planned catalog entries that require attention.
func (h *CatalogHandlers) handleAudit(w http.ResponseWriter, r *http.Request) {
	entries, err := h.svc(r).Audit(r.Context())
	if err != nil {
		httputil.WriteError(w, catalogErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

// handleDependencyMap returns a Mermaid dependency graph for the given service.
// When service is empty, all services in the workspace are included.
func (h *CatalogHandlers) handleDependencyMap(w http.ResponseWriter, r *http.Request) {
	var req catalogDepMapReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	graph, err := h.svc(r).DependencyMap(r.Context(), req.Service)
	if err != nil {
		httputil.WriteError(w, catalogErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"mermaid": graph})
}
