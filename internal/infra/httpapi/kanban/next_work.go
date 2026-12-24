// Package kbhttp — kanban.next-work handler (CD-KANBAN-NEXT-WORK): the
// unblocked frontier of the dependency graph, at CardTask granularity.
package kbhttp

import (
	"net/http"

	ctapp "github.com/samuraisatoshi/ukar/internal/app/cardtask"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// NextWorkHandlers exposes the kanban.next-work endpoint. svcFor resolves a
// workspace-scoped NextWorkService per request (X-Ukar-Workspace header),
// mirroring the other cardtask handlers' per-request factory pattern.
type NextWorkHandlers struct {
	svcFor          func(workspaceID string) *ctapp.NextWorkService
	bootWorkspaceID string
}

// NewNextWorkHandlers constructs the handlers. bootWorkspaceID is the
// fallback workspace when the caller sends no X-Ukar-Workspace header.
func NewNextWorkHandlers(svcFor func(workspaceID string) *ctapp.NextWorkService, bootWorkspaceID string) *NextWorkHandlers {
	return &NextWorkHandlers{svcFor: svcFor, bootWorkspaceID: bootWorkspaceID}
}

// Register attaches the endpoint to mux.
func (h *NextWorkHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/kanban.next-work", h.handleNextWork)
}

func (h *NextWorkHandlers) effectiveWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.bootWorkspaceID
}

type nextWorkReq struct {
	WorkspaceID string `json:"workspace_id"`
	AgentName   string `json:"agent_name"`
}

func (h *NextWorkHandlers) handleNextWork(w http.ResponseWriter, r *http.Request) {
	var req nextWorkReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws := req.WorkspaceID
	if ws == "" {
		ws = h.effectiveWS(r)
	}
	items, err := h.svcFor(ws).NextWork(r.Context(), req.AgentName)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, items)
}
