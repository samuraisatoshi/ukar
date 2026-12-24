package httpapi

import (
	"net/http"

	rbacapp "github.com/samuraisatoshi/ukar/internal/app/rbac"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
)

// RbacSvc is the app-layer surface exposed to HTTP handlers.
type RbacSvc interface {
	Show() (rbac.PolicyShowResult, error)
	Audit() (rbac.PolicyAuditResult, error)
	Validate() (rbac.PolicyValidateResult, error)
	Update(newContent, description string) (rbac.PolicyUpdateResult, error)
}

// RbacDeps bundles dependencies for RbacHandlers.
type RbacDeps struct {
	// Svc is nil when RBAC is disabled (env vars absent).
	Svc RbacSvc
}

// RbacHandlers dispatches POST /tools/rbac.* requests.
type RbacHandlers struct{ d RbacDeps }

// NewRbacHandlers constructs RbacHandlers.
// When deps.Svc is nil, all handlers return a disabled status response.
func NewRbacHandlers(d RbacDeps) *RbacHandlers { return &RbacHandlers{d: d} }

// Register attaches every rbac tool endpoint to mux, protected by RequireToken.
func (h *RbacHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/rbac.policy-show", h.handleShow)
	mux.HandleFunc("POST /tools/rbac.policy-audit", h.handleAudit)
	mux.HandleFunc("POST /tools/rbac.policy-validate", h.handleValidate)
	mux.HandleFunc("POST /tools/rbac.policy-update", h.handleUpdate)
}

var rbacDisabledResp = map[string]string{
	"status": "disabled",
	"reason": "AZURE_TENANT_ID or AZURE_DEVOPS_PAT not configured",
}

func (h *RbacHandlers) handleShow(w http.ResponseWriter, r *http.Request) {
	if h.d.Svc == nil {
		writeJSON(w, http.StatusOK, rbacDisabledResp)
		return
	}
	result, err := h.d.Svc.Show()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *RbacHandlers) handleAudit(w http.ResponseWriter, r *http.Request) {
	if h.d.Svc == nil {
		writeJSON(w, http.StatusOK, rbacDisabledResp)
		return
	}
	result, err := h.d.Svc.Audit()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *RbacHandlers) handleValidate(w http.ResponseWriter, r *http.Request) {
	if h.d.Svc == nil {
		writeJSON(w, http.StatusOK, rbacDisabledResp)
		return
	}
	result, err := h.d.Svc.Validate()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type rbacUpdateReq struct {
	NewContent  string `json:"newContent"`
	Description string `json:"description"`
}

func (h *RbacHandlers) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if h.d.Svc == nil {
		writeJSON(w, http.StatusOK, rbacDisabledResp)
		return
	}
	var req rbacUpdateReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.NewContent == "" {
		writeError(w, http.StatusBadRequest, "newContent is required")
		return
	}
	if req.Description == "" {
		writeError(w, http.StatusBadRequest, "description is required")
		return
	}
	result, err := h.d.Svc.Update(req.NewContent, req.Description)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// compile-time assertion: *rbacapp.RbacService satisfies RbacSvc.
var _ RbacSvc = (*rbacapp.RbacService)(nil)
