package wshttp

import (
	"errors"
	"net/http"
	"os"

	"github.com/samuraisatoshi/ukar/internal/domain/contextownership"
)

// ContextOwnershipHandlers dispatches the three context.ownership-* endpoints.
// All operations are scoped to the effective workspace resolved from the
// X-Ukar-Workspace header (set by the MCP proxy from the session cwd, CD-689),
// with fallback to the boot-time UKAR_WORKSPACE_ID.
type ContextOwnershipHandlers struct {
	svc             *contextownership.ContextOwnershipService
	bootWorkspaceID string
}

// NewContextOwnershipHandlers returns handlers backed by a fresh in-memory service.
// The boot workspace ID is read from the UKAR_WORKSPACE_ID environment variable.
func NewContextOwnershipHandlers() *ContextOwnershipHandlers {
	return &ContextOwnershipHandlers{
		svc:             contextownership.NewContextOwnershipService(),
		bootWorkspaceID: os.Getenv("UKAR_WORKSPACE_ID"),
	}
}

// NewContextOwnershipHandlersWithBoot constructs handlers with an explicit boot
// workspace ID. Intended for test doubles that need to control the effective
// workspace without relying on the UKAR_WORKSPACE_ID environment variable.
func NewContextOwnershipHandlersWithBoot(bootWorkspaceID string) *ContextOwnershipHandlers {
	return &ContextOwnershipHandlers{
		svc:             contextownership.NewContextOwnershipService(),
		bootWorkspaceID: bootWorkspaceID,
	}
}

// effectiveWS returns the workspace bound to this request: the X-Ukar-Workspace
// header (set by the MCP proxy from the session cwd, CD-689/EP-066 W3) when
// present, else the boot-time default.
func (h *ContextOwnershipHandlers) effectiveWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.bootWorkspaceID
}

// Register attaches all 3 context ownership endpoints to mux.
func (h *ContextOwnershipHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/context.ownership-claim", h.handleClaim)
	mux.HandleFunc("POST /tools/context.ownership-release", h.handleRelease)
	mux.HandleFunc("POST /tools/context.ownership-list", h.handleList)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type ownershipClaimReq struct {
	ContextID string  `json:"context_id"`
	AgentName string  `json:"agent_name"`
	CardID    *string `json:"card_id"`
	Force     bool    `json:"force"`
}

type ownershipReleaseReq struct {
	ContextID string `json:"context_id"`
	AgentName string `json:"agent_name"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *ContextOwnershipHandlers) handleClaim(w http.ResponseWriter, r *http.Request) {
	var req ownershipClaimReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ContextID == "" || req.AgentName == "" {
		writeError(w, http.StatusBadRequest, "context_id and agent_name are required")
		return
	}
	wsID := h.effectiveWS(r)
	// Note: force=true is intentionally forwarded to the service, but the service
	// enforces that force only allows re-claim by the same agent — never ownership
	// theft from a different agent. The service returns OwnershipConflictError for
	// any cross-agent claim attempt, regardless of force.
	rec, err := h.svc.Claim(contextownership.ClaimRequest{
		WorkspaceID: wsID,
		ContextID:   req.ContextID,
		AgentName:   req.AgentName,
		CardID:      req.CardID,
		Force:       req.Force,
	})
	if err != nil {
		var conflictErr *contextownership.OwnershipConflictError
		if errors.As(err, &conflictErr) {
			// 403 Forbidden: caller is not authorised to take ownership from another agent.
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (h *ContextOwnershipHandlers) handleRelease(w http.ResponseWriter, r *http.Request) {
	var req ownershipReleaseReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ContextID == "" || req.AgentName == "" {
		writeError(w, http.StatusBadRequest, "context_id and agent_name are required")
		return
	}
	wsID := h.effectiveWS(r)
	released, err := h.svc.Release(wsID, req.ContextID, req.AgentName)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"released": released})
}

func (h *ContextOwnershipHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	wsID := h.effectiveWS(r)
	records := h.svc.List(wsID)
	writeJSON(w, http.StatusOK, map[string]any{"records": records})
}
