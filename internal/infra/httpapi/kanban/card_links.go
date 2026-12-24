package kbhttp

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// cardDependsReq is the payload for kanban.card-depends-on / -remove.
type cardDependsReq struct {
	ID          string `json:"id"`
	DependsOn   string `json:"depends_on"`
	WorkspaceID string `json:"workspace_id,omitempty"`
}

func (h *KanbanHandlers) handleCardDependsOn(w http.ResponseWriter, r *http.Request) {
	var req cardDependsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.DependsOn == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and depends_on are required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.DependsOn(r.Context(), req.ID, req.DependsOn); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *KanbanHandlers) handleCardDependsOnRemove(w http.ResponseWriter, r *http.Request) {
	var req cardDependsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.DependsOn == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and depends_on are required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.RemoveDependency(r.Context(), req.ID, req.DependsOn); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *KanbanHandlers) handleCardBlockedBy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		BlockedByID string `json:"blocked_by_id"`
		WorkspaceID string `json:"workspace_id,omitempty"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.BlockedByID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and blocked_by_id are required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.BlockedBy(r.Context(), req.ID, req.BlockedByID); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *KanbanHandlers) handleCardUnblock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		BlockedByID string `json:"blocked_by_id"`
		WorkspaceID string `json:"workspace_id,omitempty"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.BlockedByID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and blocked_by_id are required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.Unblock(r.Context(), req.BlockedByID, req.ID); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}
