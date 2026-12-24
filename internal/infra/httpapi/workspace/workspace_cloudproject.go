package wshttp

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// wsCloudProjectReq is the payload for workspace.cloud-project-add.
type wsCloudProjectReq struct {
	WorkspaceID string `json:"workspaceId"`
	ProjectID   string `json:"projectId"`
	Provider    string `json:"provider"`
	Env         string `json:"env"`
	IsDefault   bool   `json:"isDefault,omitempty"`
}

// wsCloudProjectRemoveReq is the payload for workspace.cloud-project-remove.
type wsCloudProjectRemoveReq struct {
	WorkspaceID string `json:"workspaceId"`
	ProjectID   string `json:"projectId"`
	Env         string `json:"env"`
}

func (h *WorkspaceHandlers) handleCloudProjectAdd(w http.ResponseWriter, r *http.Request) {
	var req wsCloudProjectReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.ProjectID == "" || req.Provider == "" || req.Env == "" {
		writeError(w, http.StatusBadRequest, "workspaceId, projectId, provider, and env are required")
		return
	}
	entry := workspace.CloudProjectEntry{
		ID:        req.ProjectID,
		Provider:  workspace.CloudProvider(req.Provider),
		Env:       req.Env,
		IsDefault: req.IsDefault,
	}
	ws, err := h.svc.UpsertCloudProject(r.Context(), req.WorkspaceID, entry)
	if err != nil {
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ws)
}

func (h *WorkspaceHandlers) handleCloudProjectRemove(w http.ResponseWriter, r *http.Request) {
	var req wsCloudProjectRemoveReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.ProjectID == "" || req.Env == "" {
		writeError(w, http.StatusBadRequest, "workspaceId, projectId, and env are required")
		return
	}
	removed, err := h.svc.RemoveCloudProject(r.Context(), req.WorkspaceID, req.ProjectID, req.Env)
	if err != nil {
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"removed": removed})
}
