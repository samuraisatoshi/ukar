package wshttp

import (
	"errors"
	"net/http"
	"strings"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

type wsRelocateReq struct {
	ID          string `json:"id"`
	Directory   string `json:"directory"`
	GitRoot     string `json:"gitRoot,omitempty"`
	WorkspaceID string `json:"workspace_id,omitempty"`
}

func relocateErrStatus(err error) int {
	if errors.Is(err, workspace.ErrNotFound) {
		return http.StatusNotFound
	}
	if errors.Is(err, appworkspace.ErrDirectoryConflict) {
		return http.StatusConflict
	}
	return http.StatusBadRequest
}

// handleRelocate updates a workspace's directory (and validates gitRoot) while
// preserving metadata, vault_rel, and language fields:
// POST /tools/workspace.relocate {id, directory, gitRoot?}.
func (h *WorkspaceHandlers) handleRelocate(w http.ResponseWriter, r *http.Request) {
	var req wsRelocateReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.ID) == "" || strings.TrimSpace(req.Directory) == "" {
		writeError(w, http.StatusBadRequest, "id and directory are required")
		return
	}
	ws, err := h.svc.Relocate(r.Context(), req.ID, req.Directory, req.GitRoot)
	if err != nil {
		writeError(w, relocateErrStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ws)
}
