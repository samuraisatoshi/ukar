// Package kbhttp — artifact ledger handlers (CD-CARD-ARTIFACT-LEDGER):
// explicit recording of files produced/touched by a card, and lookups by
// card/epic — feeds the future epic-level adversarial gate.
package kbhttp

import (
	"net/http"

	acapp "github.com/samuraisatoshi/ukar/internal/app/agentcontext"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ArtifactLedgerHandlers exposes kanban.card-artifact-record/list and
// kanban.epic-artifact-list. svcFor resolves a workspace-scoped LedgerService
// per request, mirroring the other per-workspace factory handlers.
type ArtifactLedgerHandlers struct {
	svcFor          func(workspaceID string) *acapp.LedgerService
	bootWorkspaceID string
}

// NewArtifactLedgerHandlers constructs the handlers.
func NewArtifactLedgerHandlers(svcFor func(workspaceID string) *acapp.LedgerService, bootWorkspaceID string) *ArtifactLedgerHandlers {
	return &ArtifactLedgerHandlers{svcFor: svcFor, bootWorkspaceID: bootWorkspaceID}
}

// Register attaches the endpoints to mux.
func (h *ArtifactLedgerHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/kanban.card-artifact-record", h.handleRecord)
	mux.HandleFunc("POST /tools/kanban.card-artifact-list", h.handleListByCard)
	mux.HandleFunc("POST /tools/kanban.epic-artifact-list", h.handleListByEpic)
}

func (h *ArtifactLedgerHandlers) effectiveWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.bootWorkspaceID
}

type artifactRecordReq struct {
	WorkspaceID string   `json:"workspace_id"`
	CardID      string   `json:"card_id"`
	FilePaths   []string `json:"file_paths"`
}

func (h *ArtifactLedgerHandlers) handleRecord(w http.ResponseWriter, r *http.Request) {
	var req artifactRecordReq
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
	if err := h.svcFor(ws).Record(r.Context(), req.CardID, req.FilePaths); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

type artifactListByCardReq struct {
	WorkspaceID string `json:"workspace_id"`
	CardID      string `json:"card_id"`
}

func (h *ArtifactLedgerHandlers) handleListByCard(w http.ResponseWriter, r *http.Request) {
	var req artifactListByCardReq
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
	paths, err := h.svcFor(ws).ListByCard(r.Context(), req.CardID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, paths)
}

type artifactListByEpicReq struct {
	WorkspaceID string `json:"workspace_id"`
	EpicID      string `json:"epic_id"`
}

func (h *ArtifactLedgerHandlers) handleListByEpic(w http.ResponseWriter, r *http.Request) {
	var req artifactListByEpicReq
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
	paths, err := h.svcFor(ws).ListByEpic(r.Context(), req.EpicID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, paths)
}
