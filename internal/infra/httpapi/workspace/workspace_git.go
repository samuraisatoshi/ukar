package wshttp

import (
	"net/http"

	appctx "github.com/samuraisatoshi/ukar/internal/app/context"
	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// WorkspaceGitHandlers dispatches the three workspace git-context endpoints.
type WorkspaceGitHandlers struct {
	gitCtx *appctx.GitContextService
}

// NewWorkspaceGitHandlers constructs WorkspaceGitHandlers.
func NewWorkspaceGitHandlers(gitCtx *appctx.GitContextService) *WorkspaceGitHandlers {
	return &WorkspaceGitHandlers{gitCtx: gitCtx}
}

// Register attaches all three endpoints to mux.
func (h *WorkspaceGitHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/workspace.set-git-context", h.handleSetGitContext)
	mux.HandleFunc("GET /tools/workspace.get-git-context", h.handleGetGitContext)
	mux.HandleFunc("POST /tools/workspace.resolve-path", h.handleResolvePath)
}

type setGitContextReq struct {
	SessionID   string `json:"session_id"`
	WorkspaceID string `json:"workspace_id"`
}

type getGitContextResp struct {
	Session          ctxdomain.Session   `json:"session"`
	Workspace        *wsdomain.Workspace `json:"workspace,omitempty"`
	ResolutionSource string              `json:"resolution_source"`
}

type resolvePathReq struct {
	Path            string            `json:"path"`
	SessionID       string            `json:"session_id,omitempty"`
	CardWorkspaceID string            `json:"card_workspace_id,omitempty"`
	RAGHits         []wsdomain.RAGHit `json:"rag_hits,omitempty"`
}

func (h *WorkspaceGitHandlers) handleSetGitContext(w http.ResponseWriter, r *http.Request) {
	var req setGitContextReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.SessionID == "" {
		writeError(w, http.StatusBadRequest, "session_id is required")
		return
	}
	sess, err := h.gitCtx.SetGitContext(r.Context(), req.SessionID, req.WorkspaceID)
	if err != nil {
		writeError(w, contextErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (h *WorkspaceGitHandlers) handleGetGitContext(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "session_id query param is required")
		return
	}
	ws, sess, err := h.gitCtx.GetGitContext(r.Context(), sessionID)
	if err != nil {
		writeError(w, contextErr(err), err.Error())
		return
	}
	source := "explicit"
	if sess.GitWorkspaceID == "" {
		source = "none"
	}
	writeJSON(w, http.StatusOK, getGitContextResp{
		Session:          sess,
		Workspace:        ws,
		ResolutionSource: source,
	})
}

func (h *WorkspaceGitHandlers) handleResolvePath(w http.ResponseWriter, r *http.Request) {
	var req resolvePathReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	var sessionGitWsID string
	if req.SessionID != "" {
		_, sess, err := h.gitCtx.GetGitContext(r.Context(), req.SessionID)
		if err == nil {
			sessionGitWsID = sess.GitWorkspaceID
		}
	}
	resolution, err := h.gitCtx.ResolvePath(r.Context(), req.Path, sessionGitWsID, req.CardWorkspaceID, req.RAGHits)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if resolution.Ambiguous {
		writeJSON(w, http.StatusConflict, map[string]any{
			"disambiguation_required": true,
			"candidates":              resolution.Candidates,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace":               resolution.Resolved,
		"disambiguation_required": false,
	})
}
