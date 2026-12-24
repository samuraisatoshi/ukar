package wshttp

import (
	"errors"
	"net/http"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
)

// wsDeleteReq is the payload for workspace.delete (CD-WORKSPACE-DELETE).
// Confirm is required (not omitempty) so a caller must explicitly send
// true — there is no way to hard-delete a workspace by accident via a
// missing/default field.
type wsDeleteReq struct {
	ID      string `json:"id"`
	Force   bool   `json:"force,omitempty"`
	Confirm bool   `json:"confirm"`
}

// handleDelete permanently removes a workspace — irreversible, unlike
// workspace.update status="archived". confirm=true is mandatory regardless of
// force (two independent safety flags: force = "I know it has dependents,
// proceed anyway"; confirm = "I definitely want to delete this, not a
// mistake"). Blocked by default when the workspace has dependents (real user
// work — see WorkspaceService.Delete/DependentsError) — returns 409 with the
// per-category counts. force=true skips that check; dependents are NOT
// cascade-deleted, they become orphaned.
func (h *WorkspaceHandlers) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req wsDeleteReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		writeError(w, http.StatusBadRequest, "id is required")
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "confirm must be true to delete a workspace — this is irreversible")
		return
	}
	if err := h.svc.Delete(r.Context(), req.ID, req.Force); err != nil {
		var depErr *appworkspace.DependentsError
		if errors.As(err, &depErr) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":      depErr.Error(),
				"dependents": depErr.Counts,
			})
			return
		}
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": req.ID})
}
