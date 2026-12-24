package kbhttp

// lifecycle_helpers.go — shared helpers for the kanban lifecycle
// handlers (byID, gate decode/finish, metrics). Extracted from
// lifecycle.go to keep it within the 550-line limit.

import (
	"context"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// byID decodes {id} and invokes a single-argument service action.
func (h *KanbanHandlers) byID(w http.ResponseWriter, r *http.Request, action func(ctx context.Context, id string) error) {
	var req idReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if err := action(r.Context(), req.ID); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

// decodeGate decodes a gate request and validates the required keys.
func decodeGate(w http.ResponseWriter, r *http.Request) (gateReq, bool) {
	var req gateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return gateReq{}, false
	}
	if req.CardID == "" || req.Phase == "" || req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "card_id, phase and name are required")
		return gateReq{}, false
	}
	return req, true
}

// finishGate writes the standard ok/error response for a gate mutation.
func (h *KanbanHandlers) finishGate(w http.ResponseWriter, err error) {
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

type sprintMetricsReq struct{ ID string `json:"id"` }

func (h *KanbanHandlers) handleSprintMetrics(w http.ResponseWriter, r *http.Request) {
	var req sprintMetricsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	result, err := h.sprintSvc(r).Metrics(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
