package wshttp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"

	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// WorkspaceResetHandlers implements a two-phase destructive workspace reset:
//  1. reset-with-backup: push ADO backup branch, return reset_token (5min TTL)
//  2. reset-complete: validate token, optionally dry-run, then hard-reset
//
// Both phases require workspace_root to resolve to a registered workspace via
// wsRepo.FindByDirectoryPrefix — unregistered paths are rejected with 403 (fail-closed).
type WorkspaceResetHandlers struct {
	tokens sync.Map // key: token string → workspaceResetEntry
	wsRepo wsdomain.WorkspaceRepository
}

type workspaceResetEntry struct {
	workspaceID   string // validated workspace ID (not the raw path)
	workspaceRoot string
	expiresAt     time.Time
}

// NewWorkspaceResetHandlers constructs WorkspaceResetHandlers.
// wsRepo is used to validate that workspace_root belongs to a registered workspace
// before any destructive git operation runs.
func NewWorkspaceResetHandlers(wsRepo wsdomain.WorkspaceRepository) *WorkspaceResetHandlers {
	return &WorkspaceResetHandlers{wsRepo: wsRepo}
}

// resolveRegisteredWorkspace validates that root is owned by a registered workspace.
// Returns the workspace, or writes a 403 and returns nil if not found/unregistered.
func (h *WorkspaceResetHandlers) resolveRegisteredWorkspace(ctx context.Context, w http.ResponseWriter, root string) *wsdomain.Workspace {
	if h.wsRepo == nil {
		writeError(w, http.StatusForbidden, "workspace repository unavailable — cannot validate workspace_root ownership")
		return nil
	}
	ws, err := h.wsRepo.FindByDirectoryPrefix(ctx, root)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("workspace ownership check failed: %v", err))
		return nil
	}
	if ws == nil {
		writeError(w, http.StatusForbidden, "workspace_root does not belong to any registered workspace — reset denied")
		return nil
	}
	return ws
}

// Register attaches workspace reset endpoints to mux.
func (h *WorkspaceResetHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/workspace.reset-with-backup", h.handleWithBackup)
	mux.HandleFunc("POST /tools/workspace.reset-complete", h.handleComplete)
}

// ── DTOs ──────────────────────────────────────────────────────────────────────

type workspaceResetBackupReq struct {
	WorkspaceRoot string `json:"workspace_root"`
	Message       string `json:"message,omitempty"`
}

type workspaceResetBackupResp struct {
	BackupBranch string `json:"backup_branch"`
	ResetToken   string `json:"reset_token"`
	ExpiresAt    string `json:"expires_at"`
}

type workspaceResetCompleteReq struct {
	ResetToken    string `json:"reset_token"`
	WorkspaceRoot string `json:"workspace_root"`
	DryRun        bool   `json:"dry_run,omitempty"`
}

type workspaceResetCompleteResp struct {
	Reset         bool   `json:"reset"`
	WorkspaceRoot string `json:"workspace_root"`
	DryRun        bool   `json:"dry_run,omitempty"`
	WouldReset    string `json:"would_reset,omitempty"`
}

// ── Handlers ──────────────────────────────────────────────────────────────────

func (h *WorkspaceResetHandlers) handleWithBackup(w http.ResponseWriter, r *http.Request) {
	var req workspaceResetBackupReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.WorkspaceRoot) == "" {
		writeError(w, http.StatusBadRequest, "workspace_root is required")
		return
	}

	// Ownership gate: workspace_root must resolve to a registered workspace (fail-closed).
	ws := h.resolveRegisteredWorkspace(r.Context(), w, req.WorkspaceRoot)
	if ws == nil {
		return // error already written
	}

	timestamp := time.Now().UTC().Format("20060102-150405")
	branch := fmt.Sprintf("backup/reset-%s", timestamp)

	// #nosec G204 — workspace_root validated against registered workspace registry; branch is generated
	cmd := exec.CommandContext(context.Background(), "git", "-C", req.WorkspaceRoot, "push", "ado", fmt.Sprintf("HEAD:refs/heads/%s", branch))
	if out, err := cmd.CombinedOutput(); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("backup push failed: %s", string(out)))
		return
	}

	token, err := generateToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate reset token")
		return
	}

	expiresAt := time.Now().Add(5 * time.Minute)
	// Token binds the validated workspace ID (not the raw path) so complete phase
	// can revalidate against the same registered workspace.
	h.tokens.Store(token, workspaceResetEntry{
		workspaceID:   ws.ID.String(),
		workspaceRoot: req.WorkspaceRoot,
		expiresAt:     expiresAt,
	})

	writeJSON(w, http.StatusOK, workspaceResetBackupResp{
		BackupBranch: branch,
		ResetToken:   token,
		ExpiresAt:    expiresAt.UTC().Format(time.RFC3339),
	})
}

func (h *WorkspaceResetHandlers) handleComplete(w http.ResponseWriter, r *http.Request) {
	var req workspaceResetCompleteReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.ResetToken) == "" {
		writeError(w, http.StatusBadRequest, "reset_token is required")
		return
	}
	if strings.TrimSpace(req.WorkspaceRoot) == "" {
		writeError(w, http.StatusBadRequest, "workspace_root is required")
		return
	}

	raw, ok := h.tokens.Load(req.ResetToken)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid or expired reset_token")
		return
	}
	entry := raw.(workspaceResetEntry)
	if time.Now().After(entry.expiresAt) {
		h.tokens.Delete(req.ResetToken)
		writeError(w, http.StatusBadRequest, "reset_token has expired")
		return
	}

	// Revalidate: workspace_root must still resolve to the same registered workspace
	// that was validated in the backup phase (bound by workspace ID, not raw path).
	ws := h.resolveRegisteredWorkspace(r.Context(), w, req.WorkspaceRoot)
	if ws == nil {
		return // error already written
	}
	if ws.ID.String() != entry.workspaceID {
		writeError(w, http.StatusForbidden, "workspace_root resolves to a different workspace than the one bound at backup phase — reset denied")
		return
	}

	if req.DryRun {
		writeJSON(w, http.StatusOK, workspaceResetCompleteResp{DryRun: true, WouldReset: req.WorkspaceRoot})
		return
	}

	// #nosec G204 — workspace_root validated against registered workspace registry and token workspace ID
	cmd := exec.CommandContext(context.Background(), "git", "-C", req.WorkspaceRoot, "reset", "--hard", "HEAD")
	if out, err := cmd.CombinedOutput(); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("reset failed: %s", string(out)))
		return
	}

	h.tokens.Delete(req.ResetToken)
	writeJSON(w, http.StatusOK, workspaceResetCompleteResp{Reset: true, WorkspaceRoot: req.WorkspaceRoot})
}

// generateToken returns a 32-byte hex-encoded random token.
func generateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
