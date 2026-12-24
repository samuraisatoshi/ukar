package icghttp

import (
	"net/http"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ─── icg.entity-refresh-status ──────────────────────────────────────────────

type entityRefreshStatusReq struct {
	ID          string `json:"entity_id"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleEntityRefreshStatus(w http.ResponseWriter, r *http.Request) {
	var req entityRefreshStatusReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "entity_id is required")
		return
	}
	updated, err := h.svc.RefreshEntityLiveStatus(icgapp.ContextWithActor(r.Context(), h.sessionID(r)), h.resolveWS(r, req.WorkspaceID), req.ID)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, updated)
}
