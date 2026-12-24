package workspace

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// GovernanceScopeResolver resolves the workspace that owns shared deployment
// governance for a request's workspace (EP-117): a component resolves to its
// parent orchestrator, everything else to itself. It is the runtime companion of
// the pure workspace.GovernanceScope rule.
type GovernanceScopeResolver struct {
	workspaces workspace.WorkspaceRepository
}

// NewGovernanceScopeResolver returns a resolver backed by the workspace repo.
func NewGovernanceScopeResolver(workspaces workspace.WorkspaceRepository) *GovernanceScopeResolver {
	return &GovernanceScopeResolver{workspaces: workspaces}
}

// GovernanceScope returns the governance-owning workspace for wsID. On any lookup
// failure (unknown workspace, repo error) it falls back to wsID itself so scoping
// degrades to per-workspace rather than leaking across workspaces.
func (r *GovernanceScopeResolver) GovernanceScope(ctx context.Context, wsID string) string {
	if r == nil || r.workspaces == nil || wsID == "" {
		return wsID
	}
	ws, err := r.workspaces.FindByID(ctx, wsID)
	if err != nil || ws == nil {
		return wsID
	}
	return workspace.GovernanceScope(ws.WorkspaceType, ws.ParentWorkspaceID, wsID)
}
