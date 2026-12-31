// Package kbhttp — agent-context resource resolve handler (CD-AGENT-CONTEXT-RESOURCE):
// backs the ukar-mcp ResourceTemplate at ukar://<workspace_id>/agent-context/{epic,card}/{id},
// reusing the SAME group-based WorkspaceAuthorizer as cardtask.decompose (actor from
// the X-Ukar-Workspace header, never from the body) and the ProfileService/LedgerService
// built for CD-AGENT-PROFILE-HIERARCHY/CD-CARD-ARTIFACT-LEDGER — never duplicated.
package kbhttp

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	acapp "github.com/samuraisatoshi/ukar/internal/app/agentcontext"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// AgentContextResourceHandlers exposes kanban.agent-context-resolve.
type AgentContextResourceHandlers struct {
	profileFor      func(workspaceID string) *acapp.ProfileService
	ledgerFor       func(workspaceID string) *acapp.LedgerService
	bootWorkspaceID string
	authorizer      WorkspaceAuthorizer
	canonicalWS     func(ctx context.Context, raw string) string
	workerContract  string
	episodicBrief   func(ctx context.Context, ws, kind, id string) any
}

// WithWorkerContract injects the immutable worker-contract header from the composition root.
func (h *AgentContextResourceHandlers) WithWorkerContract(header string) *AgentContextResourceHandlers {
	h.workerContract = header
	return h
}

// WithEpisodicBrief attaches an optional fail-open episodic briefing loader for agent-context responses.
func (h *AgentContextResourceHandlers) WithEpisodicBrief(fn func(ctx context.Context, ws, kind, id string) any) *AgentContextResourceHandlers {
	h.episodicBrief = fn
	return h
}

// NewAgentContextResourceHandlers constructs the handlers.
func NewAgentContextResourceHandlers(
	profileFor func(workspaceID string) *acapp.ProfileService,
	ledgerFor func(workspaceID string) *acapp.LedgerService,
	bootWorkspaceID string,
) *AgentContextResourceHandlers {
	return &AgentContextResourceHandlers{profileFor: profileFor, ledgerFor: ledgerFor, bootWorkspaceID: bootWorkspaceID}
}

// WithAuthorizer wires the group-based cross-workspace gate (CD-ORCHOPS-A1/B2/B3
// pattern) so an orchestrator can read a component workspace's agent-context and
// vice versa, only within the same group — never unconditionally.
func (h *AgentContextResourceHandlers) WithAuthorizer(a WorkspaceAuthorizer) *AgentContextResourceHandlers {
	h.authorizer = a
	return h
}

// Register attaches the endpoint to mux.
func (h *AgentContextResourceHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/kanban.agent-context-resolve", h.handleResolve)
}

// WithCanonicalWS wires the case-insensitive workspace-id resolver
// (CD-UKAR-WS-ID-NORMALIZATION): see CardTaskHandlers.WithCanonicalWS.
func (h *AgentContextResourceHandlers) WithCanonicalWS(f func(ctx context.Context, raw string) string) *AgentContextResourceHandlers {
	h.canonicalWS = f
	return h
}

func (h *AgentContextResourceHandlers) effectiveWS(r *http.Request) string {
	ws := r.Header.Get("X-Ukar-Workspace")
	if ws == "" {
		ws = h.bootWorkspaceID
	}
	if ws != "" && h.canonicalWS != nil {
		ws = h.canonicalWS(r.Context(), ws)
	}
	return ws
}

type agentContextResolveReq struct {
	WorkspaceID string `json:"workspace_id"`
	Kind        string `json:"kind"`
	EpicID      string `json:"epic_id"`
	CardID      string `json:"card_id"`
}

// agentContextResolveResp is an explicit tagged shape — never a flat merge of
// profile+ledger fields, to avoid key collisions between the two (real finding
// from this card's grooming). Artifacts is always [] for kind=epic (the ledger
// is card-scoped) and populated via LedgerService.ListByCard for kind=card.
type agentContextResolveResp struct {
	Kind           string      `json:"kind"`
	WorkerContract string      `json:"worker_contract"`
	Profile        interface{} `json:"profile"`
	Artifacts      []string    `json:"artifacts"`
	EpisodicMemory any         `json:"episodic_memory,omitempty"`
}

func (h *AgentContextResourceHandlers) handleResolve(w http.ResponseWriter, r *http.Request) {
	var req agentContextResolveReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	// Same fail-closed group-authorization pattern as cardtask.decompose: actor
	// is the caller's OWN workspace (header/boot default), target is the body's
	// workspace_id (defaulting to actor when absent). A cross-workspace target
	// requires a resolvable actor AND group membership.
	actor := h.effectiveWS(r)
	target := strings.TrimSpace(req.WorkspaceID)
	if target == "" {
		target = actor
	} else if h.canonicalWS != nil {
		target = h.canonicalWS(r.Context(), target)
	}
	if h.authorizer != nil && !strings.EqualFold(target, actor) {
		if actor == "" {
			httputil.WriteError(w, http.StatusForbidden, fmt.Sprintf("cannot authorize agent-context resolve into %q: caller workspace is not resolvable", target))
			return
		}
		ok, authErr := h.authorizer.IsAuthorized(r.Context(), actor, target)
		if authErr != nil {
			httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("authorization check failed: %v", authErr))
			return
		}
		if !ok {
			httputil.WriteError(w, http.StatusForbidden, fmt.Sprintf("workspace %q is not authorized to read agent-context in %q (not in the same group)", actor, target))
			return
		}
	}

	switch req.Kind {
	case "epic":
		if req.EpicID == "" {
			httputil.WriteError(w, http.StatusBadRequest, "epic_id is required for kind=epic")
			return
		}
		profile, err := h.profileFor(target).GetEpicProfile(r.Context(), req.EpicID)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		var ep any
		if h.episodicBrief != nil {
			ep = h.episodicBrief(r.Context(), target, "epic", req.EpicID)
		}
		httputil.WriteJSON(w, http.StatusOK, agentContextResolveResp{Kind: "epic", WorkerContract: h.workerContract, Profile: profile, Artifacts: []string{}, EpisodicMemory: ep})
	case "card":
		if req.CardID == "" {
			httputil.WriteError(w, http.StatusBadRequest, "card_id is required for kind=card")
			return
		}
		profile, err := h.profileFor(target).Resolve(r.Context(), req.CardID)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		artifacts, err := h.ledgerFor(target).ListByCard(r.Context(), req.CardID)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		var ep any
		if h.episodicBrief != nil {
			ep = h.episodicBrief(r.Context(), target, "card", req.CardID)
		}
		httputil.WriteJSON(w, http.StatusOK, agentContextResolveResp{Kind: "card", WorkerContract: h.workerContract, Profile: profile, Artifacts: artifacts, EpisodicMemory: ep})
	default:
		httputil.WriteError(w, http.StatusBadRequest, fmt.Sprintf("kind must be %q or %q, got %q", "epic", "card", req.Kind))
	}
}
