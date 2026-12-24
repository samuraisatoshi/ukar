// Package kbhttp — agent-context profile handlers (CD-AGENT-PROFILE-HIERARCHY):
// epic/card-scoped working context (skills/learnings/dos/donts), distinct
// from the global agentregistry identity registry.
package kbhttp

import (
	"errors"
	"net/http"

	acapp "github.com/samuraisatoshi/ukar/internal/app/agentcontext"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// AgentProfileHandlers exposes kanban.agent-profile-epic-set/card-set/resolve.
// svcFor resolves a workspace-scoped ProfileService per request, mirroring
// the other per-workspace factory handlers (NextWorkHandlers).
type AgentProfileHandlers struct {
	svcFor          func(workspaceID string) *acapp.ProfileService
	bootWorkspaceID string
}

// NewAgentProfileHandlers constructs the handlers.
func NewAgentProfileHandlers(svcFor func(workspaceID string) *acapp.ProfileService, bootWorkspaceID string) *AgentProfileHandlers {
	return &AgentProfileHandlers{svcFor: svcFor, bootWorkspaceID: bootWorkspaceID}
}

// Register attaches the endpoints to mux.
func (h *AgentProfileHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/kanban.agent-profile-epic-set", h.handleEpicSet)
	mux.HandleFunc("POST /tools/kanban.agent-profile-card-set", h.handleCardSet)
	mux.HandleFunc("POST /tools/kanban.agent-profile-resolve", h.handleResolve)
}

func (h *AgentProfileHandlers) effectiveWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.bootWorkspaceID
}

type agentProfileSetReq struct {
	WorkspaceID string   `json:"workspace_id"`
	EpicID      string   `json:"epic_id,omitempty"`
	CardID      string   `json:"card_id,omitempty"`
	Skills      []string `json:"skills"`
	Learnings   []string `json:"learnings"`
	Dos         []string `json:"dos"`
	Donts       []string `json:"donts"`
}

func (h *AgentProfileHandlers) handleEpicSet(w http.ResponseWriter, r *http.Request) {
	var req agentProfileSetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.EpicID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "epic_id is required")
		return
	}
	ws := req.WorkspaceID
	if ws == "" {
		ws = h.effectiveWS(r)
	}
	if err := h.svcFor(ws).UpsertEpicProfile(r.Context(), req.EpicID, req.Skills, req.Learnings, req.Dos, req.Donts); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *AgentProfileHandlers) handleCardSet(w http.ResponseWriter, r *http.Request) {
	var req agentProfileSetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.CardID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "card_id is required")
		return
	}
	ws := req.WorkspaceID
	if ws == "" {
		ws = h.effectiveWS(r)
	}
	if err := h.svcFor(ws).UpsertCardProfile(r.Context(), req.CardID, req.Skills, req.Learnings, req.Dos, req.Donts); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

type agentProfileResolveReq struct {
	WorkspaceID string `json:"workspace_id"`
	CardID      string `json:"card_id"`
}

func (h *AgentProfileHandlers) handleResolve(w http.ResponseWriter, r *http.Request) {
	var req agentProfileResolveReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.CardID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "card_id is required")
		return
	}
	ws := req.WorkspaceID
	if ws == "" {
		ws = h.effectiveWS(r)
	}
	result, err := h.svcFor(ws).Resolve(r.Context(), req.CardID)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, kanban.ErrNotFound) {
			status = http.StatusNotFound
		}
		httputil.WriteError(w, status, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
