// Package contracthttp exposes the EP-CONTRACT-GOV canonical contract
// registry over HTTP/MCP.
package contracthttp

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
	kbhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// contractErr maps domain errors to HTTP status codes.
func contractErr(err error) int {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrEmptyContractID),
		errors.Is(err, domain.ErrEmptyDependentWorkspaceID),
		errors.Is(err, domain.ErrEmptyDependentDomain),
		errors.Is(err, domain.ErrSelfDependency):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

// ContractDependentHandlers dispatches contract.subscribe/unsubscribe/
// dependents-list. Unlike workspace-bound repos (cardtask), the contract
// registry repos are NOT partitioned per workspace (CD-CONTRACT-A3) — a
// single shared instance backs every workspace, so this struct holds direct
// repository references, not repoFor factories.
type ContractDependentHandlers struct {
	dependents domain.ContractDependentRepository
	contracts  domain.ContractRepository
	bootWS     string
	authorizer kbhttp.WorkspaceAuthorizer
	clock      func() time.Time
}

// NewContractDependentHandlers constructs handlers. bootWS is the fallback
// actor workspace when the request carries no X-Ukar-Workspace header.
func NewContractDependentHandlers(dependents domain.ContractDependentRepository, contracts domain.ContractRepository, bootWS string) *ContractDependentHandlers {
	return &ContractDependentHandlers{dependents: dependents, contracts: contracts, bootWS: bootWS, clock: time.Now}
}

// WithAuthorizer wires the group authorizer (same WorkspaceAuthorizer used by
// CD-ORCHOPS-A1/B2/B3) so a workspace may subscribe another workspace of its
// group as a dependent. A nil authorizer disables the gate.
func (h *ContractDependentHandlers) WithAuthorizer(a kbhttp.WorkspaceAuthorizer) *ContractDependentHandlers {
	h.authorizer = a
	return h
}

// actorWS returns the workspace bound to this request: the X-Ukar-Workspace
// header when present, else the boot-time default.
func (h *ContractDependentHandlers) actorWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.bootWS
}

// Register attaches the contract dependent endpoints to mux.
func (h *ContractDependentHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/contract.subscribe", h.handleSubscribe)
	mux.HandleFunc("POST /tools/contract.unsubscribe", h.handleUnsubscribe)
	mux.HandleFunc("POST /tools/contract.dependents-list", h.handleDependentsList)
}

// resolveDependent applies the same fail-closed gate used by
// CD-ORCHOPS-A1/B2/B3: dependentWorkspaceID defaults to the actor; a
// cross-workspace value requires WorkspaceAuthorizer.IsAuthorized, and an
// unresolvable actor (no header, no boot default) is rejected rather than
// silently allowed through.
func (h *ContractDependentHandlers) resolveDependent(w http.ResponseWriter, r *http.Request, requested string) (dependent string, ok bool) {
	actor := h.actorWS(r)
	dependent = strings.TrimSpace(requested)
	if dependent == "" {
		dependent = actor
	}
	if h.authorizer == nil || dependent == actor {
		return dependent, true
	}
	if actor == "" {
		httputil.WriteError(w, http.StatusForbidden, fmt.Sprintf("cannot authorize contract subscription as %q: caller workspace is not resolvable", dependent))
		return "", false
	}
	authorized, err := h.authorizer.IsAuthorized(r.Context(), actor, dependent)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("authorization check failed: %v", err))
		return "", false
	}
	if !authorized {
		httputil.WriteError(w, http.StatusForbidden, fmt.Sprintf("workspace %q is not authorized to subscribe as %q (not in the same group)", actor, dependent))
		return "", false
	}
	return dependent, true
}

type subscribeReq struct {
	ContractID           string `json:"contract_id"`
	DependentWorkspaceID string `json:"dependent_workspace_id"`
	DependentDomain      string `json:"dependent_domain"`
}

func (h *ContractDependentHandlers) handleSubscribe(w http.ResponseWriter, r *http.Request) {
	var req subscribeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ContractID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "contract_id is required")
		return
	}
	// dependent_domain has no "caller's own domain" to default from (unlike
	// dependent_workspace_id, which defaults to the actor workspace) — it must
	// be supplied explicitly.
	if req.DependentDomain == "" {
		httputil.WriteError(w, http.StatusBadRequest, "dependent_domain is required")
		return
	}
	dependent, ok := h.resolveDependent(w, r, req.DependentWorkspaceID)
	if !ok {
		return
	}

	c, err := h.contracts.Get(r.Context(), req.ContractID)
	if err != nil {
		httputil.WriteError(w, contractErr(err), err.Error())
		return
	}
	d, err := domain.NewContractDependent(c.ID, c.OwnerWorkspaceID, c.OwnerDomain, dependent, req.DependentDomain, h.clock())
	if err != nil {
		httputil.WriteError(w, contractErr(err), err.Error())
		return
	}
	if err := h.dependents.Add(r.Context(), d); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, d)
}

type unsubscribeReq struct {
	ContractID           string `json:"contract_id"`
	DependentWorkspaceID string `json:"dependent_workspace_id"`
	DependentDomain      string `json:"dependent_domain"`
}

func (h *ContractDependentHandlers) handleUnsubscribe(w http.ResponseWriter, r *http.Request) {
	var req unsubscribeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ContractID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "contract_id is required")
		return
	}
	if req.DependentDomain == "" {
		httputil.WriteError(w, http.StatusBadRequest, "dependent_domain is required")
		return
	}
	dependent, ok := h.resolveDependent(w, r, req.DependentWorkspaceID)
	if !ok {
		return
	}
	if err := h.dependents.Remove(r.Context(), req.ContractID, dependent, req.DependentDomain); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type dependentsListReq struct {
	ContractID string `json:"contract_id"`
}

func (h *ContractDependentHandlers) handleDependentsList(w http.ResponseWriter, r *http.Request) {
	var req dependentsListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ContractID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "contract_id is required")
		return
	}
	deps, err := h.dependents.ListByContract(r.Context(), req.ContractID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, deps)
}
