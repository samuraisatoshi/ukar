package releasegovapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/releasegov"
)

// CommitDiff holds one commit SHA and its unified diff text.
type CommitDiff struct {
	SHA  string
	Diff string
}

// GitInspection captures repository state and commit-range diffs for preflight.
type GitInspection struct {
	Branch                string
	HeadSHA               string
	CleanTree             bool
	TrackedPaths          []string
	ActiveReleaseBranches []string
	Commits               []CommitDiff
}

// RepoInspector resolves workspace repositories and reads git state and policy files.
type RepoInspector interface {
	ResolveWorkspaceRoot(ctx context.Context, workspaceID string) (string, error)
	Inspect(ctx context.Context, repoRoot, baseRef, headRef string) (GitInspection, error)
	ReadPolicyFile(ctx context.Context, repoRoot string) ([]byte, bool, error)
}

// PolicyParser parses and validates a workspace release policy file.
type PolicyParser interface {
	ParsePolicy(raw []byte) (releasegov.Policy, error)
}

// SecSurfaceSummary summarizes a security surface check for one commit.
type SecSurfaceSummary struct {
	Clean              bool
	CriticalOrHighFail int
	Failing            []string
	Ref                string
}

// SecSurfaceChecker evaluates security surface checks for a workspace commit.
type SecSurfaceChecker interface {
	CheckCommit(ctx context.Context, workspaceID, sha string) (SecSurfaceSummary, error)
}

// StackVerifySummary summarizes Author!=Judge verification of base..head.
type StackVerifySummary struct {
	AllVerified     bool
	CeilingSHA      string
	UnverifiedCount int
}

// StackVerifier evaluates independent patch-id verdicts for a commit range.
type StackVerifier interface {
	Verify(ctx context.Context, workspaceID, repoRoot, baseRef, headRef string) (StackVerifySummary, error)
}

// LanderSummary reports whether a target branch has an active or completed Lander entry.
type LanderSummary struct {
	Verified  bool
	LanderID  string
	LandingID string
}

// LanderVerifier checks swarm_landing_queue for a verifying or landed record on targetBranch.
type LanderVerifier interface {
	CheckBranchLanding(ctx context.Context, workspaceID, targetBranch string) (LanderSummary, error)
}

// ReceiptStore retains PASS preflight receipts keyed by workspace, SHA, and policy hash.
type ReceiptStore interface {
	Save(r releasegov.PreflightReceipt)
	Get(workspaceID, headSHA, policyHash string) (releasegov.PreflightReceipt, bool)
}

// PushOutput is the result of a non-force git push.
type PushOutput struct {
	Remote string `json:"remote"`
	Branch string `json:"branch"`
	DryRun bool   `json:"dry_run"`
	Output string `json:"output"`
}

// GitPusher performs safe, non-force git pushes.
type GitPusher interface {
	Push(ctx context.Context, repoRoot, remote, branch string, tags, dryRun bool) (PushOutput, error)
}

// CreatePRInput holds arguments for opening a GitHub pull request.
type CreatePRInput struct {
	RepoRoot   string
	BaseBranch string
	HeadRef    string
	Title      string
	Body       string
	Draft      bool
	DryRun     bool
}

// PROutput describes a created or dry-run pull request.
type PROutput struct {
	URL    string `json:"url,omitempty"`
	DryRun bool   `json:"dry_run"`
	Output string `json:"output"`
}

// MergePRInput holds arguments for merging a GitHub pull request.
type MergePRInput struct {
	RepoRoot     string
	Number       int
	Strategy     string
	DeleteBranch bool
	DryRun       bool
}

// MergeOutput describes a merged or dry-run pull request.
type MergeOutput struct {
	Number   int    `json:"number"`
	Strategy string `json:"strategy"`
	DryRun   bool   `json:"dry_run"`
	Output   string `json:"output"`
}

// RepoHardenInput configures GitHub repository hardening and local hook checks.
type RepoHardenInput struct {
	RepoRoot       string
	Mode           string
	RequiredChecks []string
	InstallHook    bool
}

// GitHubClient wraps GitHub PR and repository hardening operations.
type GitHubClient interface {
	CreatePR(ctx context.Context, in CreatePRInput) (PROutput, error)
	MergePR(ctx context.Context, in MergePRInput) (MergeOutput, error)
	AuditOrHardenRepo(ctx context.Context, in RepoHardenInput) (releasegov.RepoHardenResult, error)
}
