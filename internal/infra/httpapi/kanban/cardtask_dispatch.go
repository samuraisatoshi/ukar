// Package kbhttp — CardTask dispatch handler (RF-16).
package kbhttp

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"

	ctapp "github.com/samuraisatoshi/ukar/internal/app/cardtask"
	"github.com/samuraisatoshi/ukar/internal/app/envregistry"
	provisionapp "github.com/samuraisatoshi/ukar/internal/app/provision"
	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/worktree"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	worktreeinfra "github.com/samuraisatoshi/ukar/internal/infra/worktree"
)

// selectorFor builds the per-request git worktree provisioner selector.
func (h *CardTaskDispatchHandlers) selectorFor(repoRoot string) ctapp.EnvSelector {
	// CD-WORKTREE-BASEDIR-CROSS-WORKSPACE-LEAK: an absolute WORKTREE_BASE_PATH
	// override is only trusted for this process's own default repo — a
	// repoRoot resolved to a foreign (dispatch-target) workspace always uses
	// the relative worktree.DefaultBaseDir instead.
	safeBaseDir := worktree.SafeBaseDir(repoRoot, h.defaultRepo, h.baseDir)
	wt := worktree.NewWorktreeProvisioningService(repoRoot, safeBaseDir, worktreeinfra.NewGitAdapter())
	return provisionapp.NewSelector(provisionapp.NewWorktreeAdapter(wt))
}

// ---------------------------------------------------------------------------
// CardTaskDispatchHandlers
// ---------------------------------------------------------------------------

// CardTaskDispatchHandlers exposes the RF-16 dispatch endpoint.
// repoRoot is resolved per-request from the effective workspace (X-Ukar-Workspace
// header → WorkspaceRepository.FindByID → ws.Directory) to prevent boot-time
// capture and support multi-workspace sessions (CD-710).
type CardTaskDispatchHandlers struct {
	repoFor         func(workspaceID string) domain.CardTaskRepository
	wsRepo          wsdomain.WorkspaceRepository
	baseDir         string
	defaultRepo     string // this process's own repo — see worktree.SafeBaseDir
	bootWorkspaceID string
	recorder        envregistry.Recorder
	authorizer      WorkspaceAuthorizer
	episodicBrief   func(ctx context.Context, ws, cardID, summary string) string
}

// WithEpisodicBrief attaches an optional fail-open episodic briefing loader for teammate prompts.
func (h *CardTaskDispatchHandlers) WithEpisodicBrief(fn func(ctx context.Context, ws, cardID, summary string) string) *CardTaskDispatchHandlers {
	h.episodicBrief = fn
	return h
}

// SetRecorder wires the durable environment registry (CD-1259, EP-121 W7) so a
// dispatched environment survives an ukar-core restart as a discoverable row. A nil
// recorder disables write-through.
func (h *CardTaskDispatchHandlers) SetRecorder(rec envregistry.Recorder) { h.recorder = rec }

// WithAuthorizer wires the group authorizer (CD-ORCHOPS-B2) so a dispatch may target a
// component workspace of the caller's group. A nil authorizer disables the gate (legacy:
// dispatch only into the caller's own workspace path).
func (h *CardTaskDispatchHandlers) WithAuthorizer(a WorkspaceAuthorizer) *CardTaskDispatchHandlers {
	h.authorizer = a
	return h
}

// NewCardTaskDispatchHandlers constructs handlers.
// wsRepo is used to resolve repoRoot per-request; it may be nil, in which case
// the handler falls back to REPO_ROOT / os.Getwd() at dispatch time (not boot).
func NewCardTaskDispatchHandlers(repoFor func(string) domain.CardTaskRepository, wsRepo wsdomain.WorkspaceRepository) *CardTaskDispatchHandlers {
	baseDir := os.Getenv("WORKTREE_BASE_PATH")
	if strings.TrimSpace(baseDir) == "" {
		baseDir = worktree.DefaultBaseDir
	}
	defaultRepo := os.Getenv("REPO_ROOT")
	if strings.TrimSpace(defaultRepo) == "" {
		if wd, err := os.Getwd(); err == nil {
			defaultRepo = wd
		}
	}
	return &CardTaskDispatchHandlers{
		repoFor:         repoFor,
		wsRepo:          wsRepo,
		baseDir:         baseDir,
		defaultRepo:     defaultRepo,
		bootWorkspaceID: "",
	}
}

// effectiveWorkspaceID returns the workspace bound to this request: the
// X-Ukar-Workspace header (set by the MCP proxy from cwd, CD-689) when present,
// else the boot-time default — resolved to its stored canonical casing
// (CD-UKAR-WS-ID-NORMALIZATION) via wsRepo.FindByID, which matches
// case-insensitively, so a mis-cased caller still dispatches into the right
// repo/worktree and group-authorization check.
func (h *CardTaskDispatchHandlers) effectiveWorkspaceID(r *http.Request) string {
	ws := r.Header.Get("X-Ukar-Workspace")
	if ws == "" {
		ws = h.bootWorkspaceID
	}
	return h.canonicalWS(r.Context(), ws)
}

// canonicalWS resolves raw to its stored canonical workspace-id casing via
// wsRepo.FindByID (case-insensitive match). Empty input, a nil wsRepo, or a
// lookup miss returns raw unchanged (fail-open, backward-compat).
func (h *CardTaskDispatchHandlers) canonicalWS(ctx context.Context, raw string) string {
	if raw == "" || h.wsRepo == nil {
		return raw
	}
	if w, err := h.wsRepo.FindByID(ctx, raw); err == nil && w != nil {
		return w.ID.String()
	}
	return raw
}

// Register attaches the dispatch endpoint to mux.
func (h *CardTaskDispatchHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/cardtask.dispatch", h.handleDispatch)
}

func (h *CardTaskDispatchHandlers) handleDispatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		WorkspaceID string `json:"workspace_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}

	// Resolve the dispatch TARGET workspace: the body's workspace_id when present,
	// else the caller's own workspace (compat). When the target differs from the
	// caller, the caller must be authorized to operate on it — orchestrator→component
	// within the same group (CD-ORCHOPS-B2, reusing the A1 group Authorizer). The
	// worktree/env is then provisioned from the TARGET component's repo, not the caller's.
	actor := h.effectiveWorkspaceID(r)
	target := strings.TrimSpace(req.WorkspaceID)
	if target == "" {
		target = actor
	} else {
		target = h.canonicalWS(r.Context(), target)
	}
	if h.authorizer != nil && actor != "" && target != "" && !strings.EqualFold(actor, target) {
		ok, authErr := h.authorizer.IsAuthorized(r.Context(), actor, target)
		if authErr != nil {
			httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("authorization check failed: %v", authErr))
			return
		}
		if !ok {
			httputil.WriteError(w, http.StatusForbidden, fmt.Sprintf("workspace %q is not authorized to dispatch into %q (not in the same group)", actor, target))
			return
		}
	}

	// Resolve repoRoot from the resolved target workspace.
	repoRoot, status, resolveErr := h.resolveRepoRootFor(r, target)
	if resolveErr != nil {
		httputil.WriteError(w, status, resolveErr.Error())
		return
	}

	svc := ctapp.NewDispatchService(h.repoFor(target), h.selectorFor(repoRoot))
	if h.episodicBrief != nil {
		svc = svc.WithEpisodicBrief(func(ctx context.Context, cardID, summary string) string {
			return h.episodicBrief(ctx, target, cardID, summary)
		})
	}

	result, dispatchErr := svc.Dispatch(r.Context(), req.ID)
	if dispatchErr != nil {
		httputil.WriteError(w, cardTaskErr(dispatchErr), dispatchErr.Error())
		return
	}
	h.recordEnv(r, target, result)
	httputil.WriteJSON(w, http.StatusOK, result)
}

// recordEnv shadows a dispatched environment into the durable registry. The env_id is
// the task id for a git worktree (which has no
// separate id). Owner is the calling session (X-Ukar-Session-ID); card_id is derived
// from the task id.
func (h *CardTaskDispatchHandlers) recordEnv(r *http.Request, workspaceID string, res ctapp.DispatchResult) {
	if h.recorder == nil {
		return
	}
	envID := res.EnvID
	if envID == "" {
		envID = res.TaskID
	}
	h.recorder.Record(envregistry.EnvRecord{
		EnvID:       envID,
		WorkspaceID: workspaceID,
		Kind:        envregistry.Kind(res.Kind),
		Branch:      res.Branch,
		Path:        res.WorktreePath,
		Owner:       r.Header.Get("X-Ukar-Session-ID"),
		OwnerKind:   "dispatch",
		CardID:      cardIDFromTask(res.TaskID),
		TaskID:      res.TaskID,
		Purpose:     "dispatch " + res.TaskID,
	})
}

// cardIDFromTask derives the parent card id from a task id by trimming a "-T<NN>"
// suffix (e.g. CD-1259-T2 → CD-1259); returns the input unchanged when absent.
func cardIDFromTask(taskID string) string {
	if i := strings.LastIndex(taskID, "-T"); i > 0 {
		return taskID[:i]
	}
	return taskID
}

// resolveRepoRootFor derives the repository root for the given workspace id
// (the dispatch TARGET, which may be a component of the caller's group — CD-ORCHOPS-B2).
//
// Resolution order:
//  1. wsID → WorkspaceRepository.FindByID → ws.Directory
//  2. REPO_ROOT env var (fallback when wsRepo is nil or wsID is empty)
//  3. os.Getwd() (last resort — error is captured, never silently swallowed)
//
// Returns (path, httpStatus, error). On success status is 0 and error is nil.
// On failure the caller must write the HTTP error and return immediately.
func (h *CardTaskDispatchHandlers) resolveRepoRootFor(r *http.Request, wsID string) (string, int, error) {

	if wsID != "" && h.wsRepo != nil {
		ws, findErr := h.wsRepo.FindByID(r.Context(), wsID)
		if findErr != nil {
			return "", http.StatusInternalServerError, fmt.Errorf("workspace lookup failed: %w", findErr)
		}
		if ws == nil {
			return "", http.StatusNotFound, fmt.Errorf("workspace %q not found — cannot resolve repoRoot", wsID)
		}
		if strings.TrimSpace(ws.GitRoot) == "" && strings.TrimSpace(ws.Directory) == "" {
			return "", http.StatusBadRequest, fmt.Errorf("workspace %q has no directory registered", wsID)
		}
		repoRoot, resolveErr := worktreeinfra.ResolveRepoRoot(ws.GitRoot, ws.Directory)
		if resolveErr != nil {
			return "", http.StatusInternalServerError, fmt.Errorf("workspace %q: %w", wsID, resolveErr)
		}
		return repoRoot, 0, nil
	}

	// Fallback: REPO_ROOT env var, then cwd.
	if root := os.Getenv("REPO_ROOT"); strings.TrimSpace(root) != "" {
		return root, 0, nil
	}
	wd, wdErr := os.Getwd()
	if wdErr != nil {
		return "", http.StatusInternalServerError, fmt.Errorf("cannot determine repoRoot: %w", wdErr)
	}
	return wd, 0, nil
}
