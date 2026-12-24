package releasegovapp

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/releasegov"
)

// PushRequest identifies a gated git push operation.
type PushRequest struct {
	WorkspaceID        string
	Remote             string
	Branch             string
	BaseRef            string
	HeadRef            string
	Tags               bool
	ForcePush          bool
	DryRun             bool
	RequireStackVerify *bool
}

// PushResult summarizes a completed or dry-run gated push.
type PushResult struct {
	OK          bool   `json:"ok"`
	DryRun      bool   `json:"dry_run"`
	Remote      string `json:"remote"`
	Branch      string `json:"branch"`
	HeadSHA     string `json:"head_sha"`
	ReceiptHash string `json:"receipt_hash"`
	Output      string `json:"output"`
}

// PRCreateRequest identifies a gated GitHub PR creation.
type PRCreateRequest struct {
	WorkspaceID        string
	Title              string
	Body               string
	BaseBranch         string
	HeadRef            string
	Draft              bool
	DryRun             bool
	RequireStackVerify *bool
}

// PRCreateResult summarizes a created or dry-run GitHub PR.
type PRCreateResult struct {
	OK          bool   `json:"ok"`
	DryRun      bool   `json:"dry_run"`
	URL         string `json:"url,omitempty"`
	HeadSHA     string `json:"head_sha"`
	ReceiptHash string `json:"receipt_hash"`
	Output      string `json:"output"`
}

// PRMergeRequest identifies a gated GitHub PR merge.
type PRMergeRequest struct {
	WorkspaceID        string
	Number             int
	Strategy           string
	BaseBranch         string
	HeadRef            string
	DeleteBranch       bool
	DryRun             bool
	RequireStackVerify *bool
}

// PRMergeResult summarizes a merged or dry-run GitHub PR.
type PRMergeResult struct {
	OK          bool   `json:"ok"`
	DryRun      bool   `json:"dry_run"`
	Number      int    `json:"number"`
	Strategy    string `json:"strategy"`
	HeadSHA     string `json:"head_sha"`
	ReceiptHash string `json:"receipt_hash"`
	Output      string `json:"output"`
}

// RepoHardenRequest configures repository hardening audit or apply mode.
type RepoHardenRequest struct {
	WorkspaceID    string
	Mode           string
	RequiredChecks []string
	InstallHook    bool
}

func (s *Service) requirePreflightPass(ctx context.Context, req PreflightRequest) (releasegov.PreflightReceipt, error) {
	receipt, err := s.Preflight(ctx, req)
	if err != nil {
		return releasegov.PreflightReceipt{}, err
	}
	if receipt.Verdict != releasegov.VerdictPass {
		return releasegov.PreflightReceipt{}, &releasegov.PreflightBlockedError{Receipt: receipt}
	}
	return receipt, nil
}

// Push runs preflight server-side and pushes only when the receipt is PASS.
func (s *Service) Push(ctx context.Context, req PushRequest) (PushResult, error) {
	if strings.TrimSpace(req.WorkspaceID) == "" {
		return PushResult{}, fmt.Errorf("%w: workspace_id is required", releasegov.ErrInvalidInput)
	}
	remote := strings.TrimSpace(req.Remote)
	if remote == "" {
		remote = "origin"
	}
	if !releasegov.IsValidBranchName(remote) {
		return PushResult{}, fmt.Errorf("%w: invalid remote %q", releasegov.ErrInvalidInput, remote)
	}
	branch := strings.TrimSpace(req.Branch)
	if branch != "" && !releasegov.IsValidBranchName(branch) {
		return PushResult{}, fmt.Errorf("%w: invalid branch %q", releasegov.ErrInvalidInput, branch)
	}

	receipt, err := s.requirePreflightPass(ctx, PreflightRequest{
		WorkspaceID:        req.WorkspaceID,
		Branch:             branch,
		BaseRef:            req.BaseRef,
		HeadRef:            req.HeadRef,
		ForcePush:          req.ForcePush,
		RequireStackVerify: req.RequireStackVerify,
	})
	if err != nil {
		return PushResult{}, err
	}
	if req.ForcePush {
		return PushResult{}, &releasegov.PreflightBlockedError{Receipt: receipt}
	}
	if s.d.Pusher == nil {
		return PushResult{}, fmt.Errorf("releasegov: git pusher is unavailable")
	}
	root, err := s.d.Inspector.ResolveWorkspaceRoot(ctx, req.WorkspaceID)
	if err != nil {
		return PushResult{}, err
	}
	targetBranch := branch
	if targetBranch == "" {
		targetBranch = receipt.Branch
	}
	out, err := s.d.Pusher.Push(ctx, root, remote, targetBranch, req.Tags, req.DryRun)
	if err != nil {
		return PushResult{}, err
	}
	return PushResult{
		OK:          true,
		DryRun:      out.DryRun,
		Remote:      out.Remote,
		Branch:      out.Branch,
		HeadSHA:     receipt.HeadSHA,
		ReceiptHash: receipt.ReceiptHash,
		Output:      out.Output,
	}, nil
}

// CreatePR runs preflight server-side before creating a GitHub pull request.
func (s *Service) CreatePR(ctx context.Context, req PRCreateRequest) (PRCreateResult, error) {
	if strings.TrimSpace(req.WorkspaceID) == "" || strings.TrimSpace(req.Title) == "" {
		return PRCreateResult{}, fmt.Errorf("%w: workspace_id and title are required", releasegov.ErrInvalidInput)
	}
	baseBranch := strings.TrimSpace(req.BaseBranch)
	if baseBranch == "" {
		baseBranch = "main"
	}
	if !releasegov.IsValidBranchName(baseBranch) {
		return PRCreateResult{}, fmt.Errorf("%w: invalid base_branch %q", releasegov.ErrInvalidInput, baseBranch)
	}
	receipt, err := s.requirePreflightPass(ctx, PreflightRequest{
		WorkspaceID:        req.WorkspaceID,
		BaseRef:            baseBranch,
		HeadRef:            req.HeadRef,
		RequireStackVerify: req.RequireStackVerify,
	})
	if err != nil {
		return PRCreateResult{}, err
	}
	if s.d.GitHub == nil {
		return PRCreateResult{}, fmt.Errorf("releasegov: github client is unavailable")
	}
	root, err := s.d.Inspector.ResolveWorkspaceRoot(ctx, req.WorkspaceID)
	if err != nil {
		return PRCreateResult{}, err
	}
	out, err := s.d.GitHub.CreatePR(ctx, CreatePRInput{
		RepoRoot:   root,
		BaseBranch: baseBranch,
		HeadRef:    req.HeadRef,
		Title:      req.Title,
		Body:       req.Body,
		Draft:      req.Draft,
		DryRun:     req.DryRun,
	})
	if err != nil {
		return PRCreateResult{}, err
	}
	return PRCreateResult{
		OK:          true,
		DryRun:      out.DryRun,
		URL:         out.URL,
		HeadSHA:     receipt.HeadSHA,
		ReceiptHash: receipt.ReceiptHash,
		Output:      out.Output,
	}, nil
}

// MergePR runs preflight server-side before merging a GitHub pull request.
func (s *Service) MergePR(ctx context.Context, req PRMergeRequest) (PRMergeResult, error) {
	if strings.TrimSpace(req.WorkspaceID) == "" || req.Number <= 0 {
		return PRMergeResult{}, fmt.Errorf("%w: workspace_id and positive PR number are required", releasegov.ErrInvalidInput)
	}
	strategy := strings.TrimSpace(req.Strategy)
	if strategy == "" {
		strategy = "merge"
	}
	if strategy != "merge" && strategy != "squash" && strategy != "rebase" {
		return PRMergeResult{}, fmt.Errorf("%w: strategy must be merge, squash, or rebase", releasegov.ErrInvalidInput)
	}
	receipt, err := s.requirePreflightPass(ctx, PreflightRequest{
		WorkspaceID:        req.WorkspaceID,
		BaseRef:            req.BaseBranch,
		HeadRef:            req.HeadRef,
		RequireStackVerify: req.RequireStackVerify,
	})
	if err != nil {
		return PRMergeResult{}, err
	}
	if s.d.GitHub == nil {
		return PRMergeResult{}, fmt.Errorf("releasegov: github client is unavailable")
	}
	root, err := s.d.Inspector.ResolveWorkspaceRoot(ctx, req.WorkspaceID)
	if err != nil {
		return PRMergeResult{}, err
	}
	out, err := s.d.GitHub.MergePR(ctx, MergePRInput{
		RepoRoot:     root,
		Number:       req.Number,
		Strategy:     strategy,
		DeleteBranch: req.DeleteBranch,
		DryRun:       req.DryRun,
	})
	if err != nil {
		return PRMergeResult{}, err
	}
	return PRMergeResult{
		OK:          true,
		DryRun:      out.DryRun,
		Number:      out.Number,
		Strategy:    out.Strategy,
		HeadSHA:     receipt.HeadSHA,
		ReceiptHash: receipt.ReceiptHash,
		Output:      out.Output,
	}, nil
}

// HardenRepo audits or applies GitHub repository protections and local pre-push hooks.
func (s *Service) HardenRepo(ctx context.Context, req RepoHardenRequest) (releasegov.RepoHardenResult, error) {
	if strings.TrimSpace(req.WorkspaceID) == "" {
		return releasegov.RepoHardenResult{}, fmt.Errorf("%w: workspace_id is required", releasegov.ErrInvalidInput)
	}
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = "audit"
	}
	if mode != "audit" && mode != "apply" {
		return releasegov.RepoHardenResult{}, fmt.Errorf("%w: mode must be audit or apply", releasegov.ErrInvalidInput)
	}
	if s.d.GitHub == nil {
		return releasegov.RepoHardenResult{}, fmt.Errorf("releasegov: github client is unavailable")
	}
	root, err := s.d.Inspector.ResolveWorkspaceRoot(ctx, req.WorkspaceID)
	if err != nil {
		return releasegov.RepoHardenResult{}, err
	}
	return s.d.GitHub.AuditOrHardenRepo(ctx, RepoHardenInput{
		RepoRoot:       root,
		Mode:           mode,
		RequiredChecks: req.RequiredChecks,
		InstallHook:    req.InstallHook,
	})
}
