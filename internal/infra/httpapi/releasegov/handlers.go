// Package releasegovhttp serves release governance and gated GitHub HTTP endpoints (CD-RELGOV-02, CD-RELGOV-03).
package releasegovhttp

import (
	"context"
	"errors"
	"net/http"

	releasegovapp "github.com/samuraisatoshi/ukar/internal/app/releasegov"
	"github.com/samuraisatoshi/ukar/internal/domain/releasegov"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// Runner executes preflight, policy-check, and gated release/GitHub operations.
type Runner interface {
	Preflight(ctx context.Context, req releasegovapp.PreflightRequest) (releasegov.PreflightReceipt, error)
	PolicyCheck(ctx context.Context, workspaceID string) (releasegovapp.PolicyCheckResult, error)
	Push(ctx context.Context, req releasegovapp.PushRequest) (releasegovapp.PushResult, error)
	CreatePR(ctx context.Context, req releasegovapp.PRCreateRequest) (releasegovapp.PRCreateResult, error)
	MergePR(ctx context.Context, req releasegovapp.PRMergeRequest) (releasegovapp.PRMergeResult, error)
	HardenRepo(ctx context.Context, req releasegovapp.RepoHardenRequest) (releasegov.RepoHardenResult, error)
}

// Canonicalize resolves the canonical workspace ID casing.
type Canonicalize func(ctx context.Context, raw string) (string, bool)

// Handlers serves release governance HTTP endpoints.
type Handlers struct {
	runner    Runner
	canonical Canonicalize
}

// NewHandlers builds releasegov HTTP handlers.
func NewHandlers(r Runner, canonical Canonicalize) *Handlers {
	return &Handlers{runner: r, canonical: canonical}
}

// Register attaches releasegov routes to mux.
func (h *Handlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/release.preflight", h.handlePreflight)
	mux.HandleFunc("POST /tools/release.policy-check", h.handlePolicyCheck)
	mux.HandleFunc("POST /tools/release.push", h.handlePush)
	mux.HandleFunc("POST /tools/github.pr-create", h.handlePRCreate)
	mux.HandleFunc("POST /tools/github.pr-merge", h.handlePRMerge)
	mux.HandleFunc("POST /tools/github.repo-harden", h.handleRepoHarden)
}

func (h *Handlers) resolveWS(w http.ResponseWriter, r *http.Request, raw string) (string, bool) {
	if raw == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return "", false
	}
	ws, ok := h.canonical(r.Context(), raw)
	if !ok {
		httputil.WriteError(w, http.StatusUnprocessableEntity, "workspace "+raw+" is not registered")
		return "", false
	}
	return ws, true
}

func writeGateError(w http.ResponseWriter, err error) {
	var blocked *releasegov.PreflightBlockedError
	if errors.As(err, &blocked) {
		httputil.WriteJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error":   blocked.Error(),
			"receipt": blocked.Receipt,
		})
		return
	}
	httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
}

func (h *Handlers) handlePreflight(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID        string `json:"workspace_id"`
		Branch             string `json:"branch,omitempty"`
		BaseRef            string `json:"base_ref,omitempty"`
		HeadRef            string `json:"head_ref,omitempty"`
		ForcePush          bool   `json:"force_push,omitempty"`
		RequireStackVerify *bool  `json:"require_stack_verify,omitempty"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := h.resolveWS(w, r, req.WorkspaceID)
	if !ok {
		return
	}
	receipt, err := h.runner.Preflight(r.Context(), releasegovapp.PreflightRequest{
		WorkspaceID:        ws,
		Branch:             req.Branch,
		BaseRef:            req.BaseRef,
		HeadRef:            req.HeadRef,
		ForcePush:          req.ForcePush,
		RequireStackVerify: req.RequireStackVerify,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, receipt)
}

func (h *Handlers) handlePolicyCheck(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := h.resolveWS(w, r, req.WorkspaceID)
	if !ok {
		return
	}
	res, err := h.runner.PolicyCheck(r.Context(), ws)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}

func (h *Handlers) handlePush(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID        string `json:"workspace_id"`
		Remote             string `json:"remote,omitempty"`
		Branch             string `json:"branch,omitempty"`
		BaseRef            string `json:"base_ref,omitempty"`
		HeadRef            string `json:"head_ref,omitempty"`
		Tags               bool   `json:"tags,omitempty"`
		ForcePush          bool   `json:"force_push,omitempty"`
		DryRun             bool   `json:"dry_run,omitempty"`
		RequireStackVerify *bool  `json:"require_stack_verify,omitempty"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := h.resolveWS(w, r, req.WorkspaceID)
	if !ok {
		return
	}
	res, err := h.runner.Push(r.Context(), releasegovapp.PushRequest{
		WorkspaceID:        ws,
		Remote:             req.Remote,
		Branch:             req.Branch,
		BaseRef:            req.BaseRef,
		HeadRef:            req.HeadRef,
		Tags:               req.Tags,
		ForcePush:          req.ForcePush,
		DryRun:             req.DryRun,
		RequireStackVerify: req.RequireStackVerify,
	})
	if err != nil {
		writeGateError(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}

func (h *Handlers) handlePRCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID        string `json:"workspace_id"`
		Title              string `json:"title"`
		Body               string `json:"body,omitempty"`
		BaseBranch         string `json:"base_branch,omitempty"`
		HeadRef            string `json:"head_ref,omitempty"`
		Draft              bool   `json:"draft,omitempty"`
		DryRun             bool   `json:"dry_run,omitempty"`
		RequireStackVerify *bool  `json:"require_stack_verify,omitempty"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := h.resolveWS(w, r, req.WorkspaceID)
	if !ok {
		return
	}
	res, err := h.runner.CreatePR(r.Context(), releasegovapp.PRCreateRequest{
		WorkspaceID:        ws,
		Title:              req.Title,
		Body:               req.Body,
		BaseBranch:         req.BaseBranch,
		HeadRef:            req.HeadRef,
		Draft:              req.Draft,
		DryRun:             req.DryRun,
		RequireStackVerify: req.RequireStackVerify,
	})
	if err != nil {
		writeGateError(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}

func (h *Handlers) handlePRMerge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID        string `json:"workspace_id"`
		Number             int    `json:"number"`
		Strategy           string `json:"strategy,omitempty"`
		BaseBranch         string `json:"base_branch,omitempty"`
		HeadRef            string `json:"head_ref,omitempty"`
		DeleteBranch       bool   `json:"delete_branch,omitempty"`
		DryRun             bool   `json:"dry_run,omitempty"`
		RequireStackVerify *bool  `json:"require_stack_verify,omitempty"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := h.resolveWS(w, r, req.WorkspaceID)
	if !ok {
		return
	}
	res, err := h.runner.MergePR(r.Context(), releasegovapp.PRMergeRequest{
		WorkspaceID:        ws,
		Number:             req.Number,
		Strategy:           req.Strategy,
		BaseBranch:         req.BaseBranch,
		HeadRef:            req.HeadRef,
		DeleteBranch:       req.DeleteBranch,
		DryRun:             req.DryRun,
		RequireStackVerify: req.RequireStackVerify,
	})
	if err != nil {
		writeGateError(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}

func (h *Handlers) handleRepoHarden(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID    string   `json:"workspace_id"`
		Mode           string   `json:"mode,omitempty"`
		RequiredChecks []string `json:"required_checks,omitempty"`
		InstallHook    bool     `json:"install_hook,omitempty"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := h.resolveWS(w, r, req.WorkspaceID)
	if !ok {
		return
	}
	res, err := h.runner.HardenRepo(r.Context(), releasegovapp.RepoHardenRequest{
		WorkspaceID:    ws,
		Mode:           req.Mode,
		RequiredChecks: req.RequiredChecks,
		InstallHook:    req.InstallHook,
	})
	if err != nil {
		writeGateError(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}
