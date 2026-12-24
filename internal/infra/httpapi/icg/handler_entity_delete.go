package icghttp

import (
	"errors"
	"net/http"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ─── icg.entity-delete ────────────────────────────────────────────────────────

// entityDeleteReq accepts the entity id as entity_id (the original field) or
// id (the name icg.entity-update uses).
type entityDeleteReq struct {
	ID          string `json:"entity_id"`
	AltID       string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Reason      string `json:"reason"`
	Cascade     bool   `json:"cascade"`
}

func (h *ICGHandlers) handleEntityDelete(w http.ResponseWriter, r *http.Request) {
	var req entityDeleteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	id := req.ID
	if id == "" {
		id = req.AltID
	}
	if id == "" {
		httputil.WriteError(w, http.StatusBadRequest, "entity_id is required")
		return
	}
	res, err := h.svc.RemoveEntity(icgapp.ContextWithActor(r.Context(), h.sessionID(r)), h.resolveWS(r, req.WorkspaceID), id, req.Reason, req.Cascade)
	if err != nil {
		writeCorrectionErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}

// writeCorrectionErr maps a correction failure to its status; an unavailable correction
// carries a static, safe message, unlike the masked 5xx of unknown failures.
func writeCorrectionErr(w http.ResponseWriter, err error) {
	if errors.Is(err, icg.ErrCorrectionUnavailable) {
		httputil.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	httputil.WriteError(w, icgErr(err), err.Error())
}
