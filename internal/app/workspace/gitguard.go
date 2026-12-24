package workspace

import (
	"context"
	"fmt"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// ToolKind classifies a git tool by mutation risk level.
type ToolKind uint8

const (
	KindRead         ToolKind = iota // read-only git state — workspace optional
	KindLocalMutate                  // local branch/worktree — implicit fallback ok
	KindRemoteMutate                 // PR create/merge/abandon — workspace required
)

// GuardInput describes a git tool invocation to be evaluated by GitGuard.
type GuardInput struct {
	Kind         ToolKind
	WorkspaceID  string // explicit workspace_id param (may be empty)
	SessionID    string // session_id for git context lookup (may be empty)
	SourceBranch string // branch name for scoring resolution (may be empty)
}

// Warning is a non-blocking advisory returned alongside a guard result.
type Warning struct {
	Code    string
	Message string
}

// Decision is the guard verdict for a single invocation.
// Invariant is the code of the violated rule; empty when Allowed is true.
type Decision struct {
	Allowed   bool
	Invariant string
	Message   string
}

// GuardResult bundles the workspace resolution and guard decision.
// The caller uses Workspace directly to avoid double-resolution latency.
type GuardResult struct {
	Resolution wsdomain.WorkspaceResolution
	Workspace  *wsdomain.Workspace // non-nil when a workspace was resolved
	Decision   Decision
	Warnings   []Warning
}

// GitGuard enforces workspace-scoped invariants on git operations.
//
//	I1 DISAMBIGUATION_REQUIRED    hard-deny: ambiguous path for remote-mutate
//	I2 WORKSPACE_MISMATCH         soft-warn: resolved workspace != session context
//	I3 BRANCH_WORKSPACE_MISMATCH  hard-deny: branch resolves to workspace that
//	                               conflicts with the session git context
//	I4 WORKSPACE_REQUIRED         hard-deny: remote-mutate with no resolved workspace
type GitGuard struct {
	workspaces wsdomain.WorkspaceRepository
	sessions   ctxdomain.SessionRepository
	resolver   *wsdomain.WorkspaceResolver
}

// NewGitGuard constructs a GitGuard. Both repositories are required.
func NewGitGuard(workspaces wsdomain.WorkspaceRepository, sessions ctxdomain.SessionRepository) *GitGuard {
	return &GitGuard{
		workspaces: workspaces,
		sessions:   sessions,
		resolver:   wsdomain.NewWorkspaceResolver(workspaces),
	}
}

// Evaluate resolves the workspace for input and checks invariants I1-I4.
// A single resolution pass is performed; GuardResult.Workspace is the resolved
// workspace (nil when unresolved or denied).
func (g *GitGuard) Evaluate(ctx context.Context, input GuardInput) (GuardResult, error) {
	var res GuardResult

	// Step 1: explicit workspace_id
	if input.WorkspaceID != "" {
		ws, err := g.workspaces.FindByID(ctx, input.WorkspaceID)
		if err != nil || ws == nil {
			return guardDeny(res, "I4", fmt.Sprintf("workspace %q not found", input.WorkspaceID)), nil
		}
		res.Workspace = ws
		res.Resolution = wsdomain.WorkspaceResolution{Resolved: ws}
	}

	// Retrieve session git context (used for scoring hints and I2/I3 checks)
	var sessionGitWsID string
	if input.SessionID != "" {
		if sess, err := g.sessions.FindByID(ctx, input.SessionID); err == nil {
			sessionGitWsID = sess.GitWorkspaceID
		}
	}

	// Step 2: session git context
	if res.Workspace == nil && sessionGitWsID != "" {
		ws, err := g.workspaces.FindByID(ctx, sessionGitWsID)
		if err == nil && ws != nil {
			res.Workspace = ws
			res.Resolution = wsdomain.WorkspaceResolution{Resolved: ws}
		}
	}

	// Step 3: branch-name scoring (only when still unresolved)
	if res.Workspace == nil && input.SourceBranch != "" {
		hints := wsdomain.ResolveHints{SessionGitWorkspaceID: sessionGitWsID}
		scoring, err := g.resolver.ResolveWithScoring(ctx, input.SourceBranch, hints)
		if err != nil {
			return guardDeny(res, "I4", "workspace resolver: "+err.Error()), nil
		}
		res.Resolution = scoring
		if scoring.Resolved != nil {
			res.Workspace = scoring.Resolved
		}
	}

	// Invariant I3: branch-auto-resolved workspace conflicts with session context.
	// Explicit workspace_id (step 1) takes priority; I3 fires only when scoring
	// produces a workspace that disagrees with the session declared git context.
	if res.Workspace != nil && sessionGitWsID != "" &&
		input.WorkspaceID == "" &&
		res.Workspace.ID.String() != sessionGitWsID {
		return guardDeny(res, "I3", fmt.Sprintf(
			"branch resolved workspace %q conflicts with session git context %q"+
				" — call workspace.set-git-context to align",
			res.Workspace.ID.String(), sessionGitWsID)), nil
	}

	// Invariant I1: disambiguation required for remote-mutate
	if res.Resolution.Ambiguous && input.Kind == KindRemoteMutate {
		return guardDeny(res, "I1",
			"workspace ambiguous — call workspace.resolve-path then workspace.set-git-context"), nil
	}

	// Invariant I4: workspace required for remote-mutate
	if res.Workspace == nil && input.Kind == KindRemoteMutate {
		return guardDeny(res, "I4",
			"workspace_id or session git context required for PR operations"), nil
	}

	// Invariant I2: soft warning when explicit override differs from session context
	if res.Workspace != nil && sessionGitWsID != "" &&
		res.Workspace.ID.String() != sessionGitWsID {
		res.Warnings = append(res.Warnings, Warning{
			Code: "I2",
			Message: fmt.Sprintf("workspace %q overrides session git context %q",
				res.Workspace.ID.String(), sessionGitWsID),
		})
	}

	res.Decision = Decision{Allowed: true}
	return res, nil
}

// guardDeny stamps a hard-deny decision onto res and returns it.
func guardDeny(res GuardResult, invariant, message string) GuardResult {
	res.Decision = Decision{Allowed: false, Invariant: invariant, Message: message}
	return res
}
