package wshttp

import (
	"net/http"
)

// wsExternalPathReq is the payload for workspace.external-path-add.
type wsExternalPathReq struct {
	WorkspaceID string `json:"workspaceId"`
	Path        string `json:"path"`
	Reason      string `json:"reason,omitempty"`
}

// wsExternalPathRemoveReq is the payload for workspace.external-path-remove.
type wsExternalPathRemoveReq struct {
	WorkspaceID string `json:"workspaceId"`
	Path        string `json:"path"`
}

func (h *WorkspaceHandlers) handleExternalPathAdd(w http.ResponseWriter, r *http.Request) {
	var req wsExternalPathReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.Path == "" {
		writeError(w, http.StatusBadRequest, "workspaceId and path are required")
		return
	}
	ws, err := h.svc.AddExternalPath(r.Context(), req.WorkspaceID, req.Path, req.Reason)
	if err != nil {
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ws)
}

func (h *WorkspaceHandlers) handleExternalPathRemove(w http.ResponseWriter, r *http.Request) {
	var req wsExternalPathRemoveReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.Path == "" {
		writeError(w, http.StatusBadRequest, "workspaceId and path are required")
		return
	}
	removed, err := h.svc.RemoveExternalPath(r.Context(), req.WorkspaceID, req.Path)
	if err != nil {
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"removed": removed})
}
