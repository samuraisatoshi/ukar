package wshttp

import (
	"net/http"
	"os/exec"
	"strings"

	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// GitstateHandlers serves POST /tools/gitstate — returns git state
// (branch, status, recent log) for a workspace's directory.
type GitstateHandlers struct {
	wsRepo wsdomain.WorkspaceRepository
}

// NewGitstateHandlers constructs the handler.
func NewGitstateHandlers(wsRepo wsdomain.WorkspaceRepository) *GitstateHandlers {
	return &GitstateHandlers{wsRepo: wsRepo}
}

// Register attaches the gitstate endpoint to mux.
func (h *GitstateHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/gitstate", h.handleGitstate)
}

type gitstateReq struct {
	WorkspaceID string `json:"workspace_id"`
	SessionID   string `json:"session_id"`
}

type gitstateResp struct {
	WorkspaceID string `json:"workspace_id"`
	Directory   string `json:"directory"`
	Branch      string `json:"branch"`
	Status      string `json:"status"`
	RecentLog   string `json:"recent_log"`
}

func (h *GitstateHandlers) handleGitstate(w http.ResponseWriter, r *http.Request) {
	var req gitstateReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	ws, err := h.wsRepo.FindByID(r.Context(), req.WorkspaceID)
	if err != nil {
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	if ws == nil {
		writeError(w, http.StatusNotFound, "workspace not found: "+req.WorkspaceID)
		return
	}
	writeJSON(w, http.StatusOK, gitstateResp{
		WorkspaceID: ws.ID.String(),
		Directory:   ws.Directory,
		Branch:      strings.TrimSpace(gitExec(ws.Directory, "rev-parse", "--abbrev-ref", "HEAD")),
		Status:      strings.TrimSpace(gitExec(ws.Directory, "status", "--porcelain", "-b")),
		RecentLog:   strings.TrimSpace(gitExec(ws.Directory, "log", "--oneline", "-5")),
	})
}

// gitExec runs git -C dir <args> and returns stdout; returns empty on error.
func gitExec(dir string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, _ := cmd.Output()
	return string(out)
}
