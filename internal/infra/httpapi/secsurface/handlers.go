// Package secsurfacehttp serves POST /tools/security.surface-check (CD-SECSURF-EVALUATOR).
// The MCP tool security_surface-check calls it. Rules: docs/oracle-guides/security-surface-check.md.
package secsurfacehttp

import (
	"context"
	"net/http"

	secsurfaceapp "github.com/samuraisatoshi/ukar/internal/app/secsurface"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// Checker runs the check of a workspace commit.
type Checker interface {
	Check(ctx context.Context, workspaceID, rev string) (secsurfaceapp.CheckOutput, error)
}

// Canonicalize gives the stored casing of a workspace id; ok is false for an unknown workspace.
type Canonicalize func(ctx context.Context, raw string) (string, bool)

// Handlers serve the security surface check.
type Handlers struct {
	checker   Checker
	canonical Canonicalize
}

// NewHandlers builds the handlers. The body workspace_id is canonicalized, so that the report key and its ref match the caller scope.
func NewHandlers(c Checker, canonical Canonicalize) *Handlers {
	return &Handlers{checker: c, canonical: canonical}
}

// Register adds the route.
func (h *Handlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/security.surface-check", h.handleCheck)
}

type checkReq struct {
	WorkspaceID string `json:"workspace_id"`
	SHA         string `json:"sha"`
}

func (h *Handlers) handleCheck(w http.ResponseWriter, r *http.Request) {
	var req checkReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.SHA == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id and sha are required")
		return
	}
	ws, ok := h.canonical(r.Context(), req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusUnprocessableEntity, "workspace "+req.WorkspaceID+" is not registered")
		return
	}
	out, err := h.checker.Check(r.Context(), ws, req.SHA)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, out)
}
