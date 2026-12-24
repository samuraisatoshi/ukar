package icghttp

import (
	"net/http"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ─── icg.edge-unlink ──────────────────────────────────────────────────────────

// edgeUnlinkReq accepts the edge id as id (the name icg.edge-link uses) or
// edge_id.
type edgeUnlinkReq struct {
	ID          string `json:"id"`
	EdgeID      string `json:"edge_id"`
	WorkspaceID string `json:"workspace_id"`
	Reason      string `json:"reason"`
}

func (h *ICGHandlers) handleEdgeUnlink(w http.ResponseWriter, r *http.Request) {
	var req edgeUnlinkReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	id := req.ID
	if id == "" {
		id = req.EdgeID
	}
	if id == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id (the edge id) is required")
		return
	}
	res, err := h.svc.UnlinkEdge(icgapp.ContextWithActor(r.Context(), h.sessionID(r)), h.resolveWS(r, req.WorkspaceID), id, req.Reason)
	if err != nil {
		writeCorrectionErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}

// ─── icg.entity-retype ────────────────────────────────────────────────────────

type entityRetypeReq struct {
	ID          string `json:"id"`
	TypeID      string `json:"type_id"`
	NewID       string `json:"new_id"`
	WorkspaceID string `json:"workspace_id"`
	Reason      string `json:"reason"`
}

func (h *ICGHandlers) handleEntityRetype(w http.ResponseWriter, r *http.Request) {
	var req entityRetypeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.TypeID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and type_id are required")
		return
	}
	res, err := h.svc.RetypeEntity(icgapp.ContextWithActor(r.Context(), h.sessionID(r)), h.resolveWS(r, req.WorkspaceID), req.ID, req.TypeID, req.NewID, req.Reason)
	if err != nil {
		writeCorrectionErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}
