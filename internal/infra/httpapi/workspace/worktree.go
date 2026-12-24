package wshttp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/app/envregistry"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/worktree"
	worktreeinfra "github.com/samuraisatoshi/ukar/internal/infra/worktree"
)

// CardTargetReader resolves a card to its target workspace.
type CardTargetReader interface {
	GetCard(ctx context.Context, id string) (kanban.Card, error)
}

// WorktreeHandlers dispatches POST /tools/worktree.manage.
// WorkspaceID or CardID in the request resolves repoRoot from the workspace
// registry. Falls back to REPO_ROOT env when neither is provided.
type WorktreeHandlers struct {
	baseDir         string
	defaultRepo     string
	bootWorkspaceID string // boot-time default workspace (from X-Ukar-Workspace or env)
	wsRepo          wsdomain.WorkspaceRepository
	cardReader      CardTargetReader
	recorder        envregistry.Recorder
}

// SetRecorder wires the durable environment registry (CD-1259, EP-121 W7) so a
// worktree.manage provision survives an ukar-core restart as a discoverable row, and a
// release clears it. A nil recorder disables write-through.
func (h *WorktreeHandlers) SetRecorder(rec envregistry.Recorder) { h.recorder = rec }

// NewWorktreeHandlers constructs workspace-aware worktree handlers.
// wsRepo and cardReader may be nil — resolution then falls back to REPO_ROOT.
func NewWorktreeHandlers(wsRepo wsdomain.WorkspaceRepository, cardReader CardTargetReader) *WorktreeHandlers {
	baseDir := os.Getenv("WORKTREE_BASE_PATH")
	if strings.TrimSpace(baseDir) == "" {
		baseDir = worktree.DefaultBaseDir
	}
	repoRoot := os.Getenv("REPO_ROOT")
	if strings.TrimSpace(repoRoot) == "" {
		wd, _ := os.Getwd()
		repoRoot = wd
	}
	return &WorktreeHandlers{
		baseDir:         baseDir,
		defaultRepo:     repoRoot,
		bootWorkspaceID: os.Getenv("UKAR_WORKSPACE_ID"),
		wsRepo:          wsRepo,
		cardReader:      cardReader,
	}
}

// effectiveWS returns the workspace bound to this request: the X-Ukar-Workspace
// header (set by the MCP proxy from the session cwd, CD-689) when present, else
// the boot-time default.
func (h *WorktreeHandlers) effectiveWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.bootWorkspaceID
}

// NewWorktreeHandlersWithBoot constructs WorktreeHandlers with an explicit
// boot workspace ID. Intended for test doubles that need to control the
// effective workspace without relying on the UKAR_WORKSPACE_ID env var.
func NewWorktreeHandlersWithBoot(wsRepo wsdomain.WorkspaceRepository, cardReader CardTargetReader, bootWorkspaceID string) *WorktreeHandlers {
	baseDir := os.Getenv("WORKTREE_BASE_PATH")
	if strings.TrimSpace(baseDir) == "" {
		baseDir = worktree.DefaultBaseDir
	}
	repoRoot := os.Getenv("REPO_ROOT")
	if strings.TrimSpace(repoRoot) == "" {
		wd, _ := os.Getwd()
		repoRoot = wd
	}
	return &WorktreeHandlers{
		baseDir:         baseDir,
		defaultRepo:     repoRoot,
		bootWorkspaceID: bootWorkspaceID,
		wsRepo:          wsRepo,
		cardReader:      cardReader,
	}
}

// Register attaches the worktree.manage endpoint to mux.
func (h *WorktreeHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/worktree.manage", h.handleManage)
}

type worktreeManageReq struct {
	Action      worktree.WorktreeAction `json:"action"`
	CardID      string                  `json:"card_id"`
	WorkspaceID string                  `json:"workspace_id"`
	SessionID   string                  `json:"session_id"`
}

type worktreeManageResp struct {
	worktree.ManageResult
	RepoRoot          string `json:"repo_root"`
	WorkspaceImplicit bool   `json:"workspace_implicit,omitempty"`
}

// repoResolutionError carries the HTTP status a resolveRepoRoot failure must
// be reported with, so handleManage does not need to re-derive it.
type repoResolutionError struct {
	status int
	msg    string
}

func (e *repoResolutionError) Error() string { return e.msg }

func errRegistryUnavailable(hint string) error {
	return &repoResolutionError{status: http.StatusInternalServerError, msg: "workspace registry unavailable, cannot resolve " + hint}
}

func errNotFound(msg string) error {
	return &repoResolutionError{status: http.StatusNotFound, msg: msg}
}

// errRepoRootInvalid wraps a worktreeinfra.ResolveRepoRoot failure for a
// resolved workspace (CD-WORKSPACE-GITROOT-FIELD): the workspace record
// exists but its GitRoot/Directory configuration is invalid — a data/
// registration problem, not something the caller's request can fix, so it is
// reported as 500 with the underlying remediation message intact.
func errRepoRootInvalid(workspaceID string, cause error) error {
	return &repoResolutionError{
		status: http.StatusInternalServerError,
		msg:    "workspace " + workspaceID + ": " + cause.Error(),
	}
}

// resolveRepoRoot returns the workspace directory for the request.
// Priority: explicit workspace_id → card target workspace → REPO_ROOT fallback.
//
// An explicit workspace_id or card_id that fails to resolve returns an error
// instead of silently falling back to defaultRepo (CD-WORKTREE-MANAGE-SILENT-
// REPO-FALLBACK) — Provision/Release/PruneAll must never run against a
// different repository than the one explicitly requested. The implicit
// fallback (defaultRepo, implicit=true) is preserved only for the case where
// neither hint is supplied at all, and for a card that resolves but simply
// has no TargetWorkspaceID bound (not a resolution failure, just unset).
func (h *WorktreeHandlers) resolveRepoRoot(ctx context.Context, workspaceID, cardID string) (string, bool, error) {
	if workspaceID != "" {
		if h.wsRepo == nil {
			return "", false, errRegistryUnavailable("workspace_id " + workspaceID)
		}
		ws, err := h.wsRepo.FindByID(ctx, workspaceID)
		if err != nil || ws == nil {
			return "", false, errNotFound("workspace not found: " + workspaceID)
		}
		repoRoot, err := worktreeinfra.ResolveRepoRoot(ws.GitRoot, ws.Directory)
		if err != nil {
			return "", false, errRepoRootInvalid(workspaceID, err)
		}
		return repoRoot, false, nil
	}
	if cardID != "" {
		if h.cardReader == nil || h.wsRepo == nil {
			return "", false, errRegistryUnavailable("card_id " + cardID)
		}
		card, err := h.cardReader.GetCard(ctx, cardID)
		if err != nil {
			return "", false, errNotFound("card not found: " + cardID)
		}
		if card.TargetWorkspaceID == "" {
			return h.defaultRepo, true, nil
		}
		ws, err := h.wsRepo.FindByID(ctx, card.TargetWorkspaceID)
		if err != nil || ws == nil {
			return "", false, errNotFound("card " + cardID + " target workspace not found: " + card.TargetWorkspaceID)
		}
		repoRoot, err := worktreeinfra.ResolveRepoRoot(ws.GitRoot, ws.Directory)
		if err != nil {
			return "", false, errRepoRootInvalid(card.TargetWorkspaceID, err)
		}
		return repoRoot, false, nil
	}
	return h.defaultRepo, true, nil
}

func (h *WorktreeHandlers) handleManage(w http.ResponseWriter, r *http.Request) {
	var req worktreeManageReq
	if !decodeJSON(w, r, &req) {
		return
	}
	// Cross-workspace guard: reject when the request body supplies a workspace_id
	// that diverges from the session's effective workspace (header > boot default).
	// This prevents a caller from running Provision/Release/PruneAll against an
	// arbitrary workspace by supplying a different workspace_id in the payload.
	if req.WorkspaceID != "" {
		effectiveWS := h.effectiveWS(r)
		if effectiveWS != "" && req.WorkspaceID != effectiveWS {
			writeError(w, http.StatusForbidden, "workspace_id does not match the session workspace")
			return
		}
	}
	repoRoot, implicit, err := h.resolveRepoRoot(r.Context(), req.WorkspaceID, req.CardID)
	if err != nil {
		status := http.StatusInternalServerError
		var rerr *repoResolutionError
		if errors.As(err, &rerr) {
			status = rerr.status
		}
		writeError(w, status, err.Error())
		return
	}

	if err := assertGitRepo(repoRoot); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// CD-WORKTREE-BASEDIR-CROSS-WORKSPACE-LEAK: an absolute WORKTREE_BASE_PATH
	// override is only trusted for this process's own default repo — a
	// repoRoot resolved to a foreign workspace always uses the relative
	// DefaultBaseDir instead, so it is joined under the ACTUAL resolved repo.
	safeBaseDir := worktree.SafeBaseDir(repoRoot, h.defaultRepo, h.baseDir)
	svc := worktree.NewWorktreeProvisioningService(repoRoot, safeBaseDir, worktreeinfra.NewGitAdapter())
	var result worktree.ManageResult
	var svcErr error
	switch req.Action {
	case worktree.ActionProvision:
		result, svcErr = svc.Provision(req.CardID)
	case worktree.ActionRelease:
		result, svcErr = svc.Release(req.CardID)
	case worktree.ActionPruneAll:
		result, svcErr = svc.PruneAll()
	case worktree.ActionListActive:
		result, svcErr = svc.ListActive()
	default:
		writeError(w, http.StatusBadRequest, "action must be one of: provision, release, pruneAll, listActive")
		return
	}
	if svcErr != nil {
		code := http.StatusBadRequest
		if req.Action == worktree.ActionPruneAll || req.Action == worktree.ActionListActive {
			code = http.StatusInternalServerError
		}
		writeError(w, code, svcErr.Error())
		return
	}
	h.recordEnv(r, req, result)
	writeJSON(w, http.StatusOK, worktreeManageResp{ManageResult: result, RepoRoot: repoRoot, WorkspaceImplicit: implicit})
}

// recordEnv shadows a worktree.manage provision into the durable registry (env_id =
// card id) and clears it on release, so manually-provisioned worktrees are discoverable
// across an ukar-core restart. Other actions (pruneAll/listActive) do not mutate a single
// environment and are not recorded here.
func (h *WorktreeHandlers) recordEnv(r *http.Request, req worktreeManageReq, result worktree.ManageResult) {
	if h.recorder == nil {
		return
	}
	switch req.Action {
	case worktree.ActionProvision:
		h.recorder.Record(envregistry.EnvRecord{
			EnvID:       req.CardID,
			WorkspaceID: h.effectiveWS(r),
			Kind:        envregistry.KindWorktree,
			Branch:      result.Branch,
			Path:        result.Path,
			Owner:       req.SessionID,
			OwnerKind:   "manual",
			CardID:      req.CardID,
			Purpose:     "worktree.manage " + req.CardID,
		})
	case worktree.ActionRelease:
		h.recorder.Forget(req.CardID)
	}
}

// assertGitRepo returns an error when dir is not a valid git repository.
func assertGitRepo(dir string) error {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--git-dir")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%q is not a git repository", dir)
	}
	return nil
}
