package workspace

import (
	"context"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// WorkspaceAuthService implements workspace.Authorizer.
// A cross-workspace query from requestorID to targetID is permitted when:
//   - requestorID == targetID (same workspace, always allowed)
//   - target.ParentWorkspaceID == requestorID (requestor is the parent/orchestrator)
//   - a WorkspaceDep link exists from requestorID to targetID
type WorkspaceAuthService struct {
	workspaces workspace.WorkspaceRepository
	deps       workspace.WorkspaceDepRepository
}

var _ workspace.Authorizer = (*WorkspaceAuthService)(nil)

// NewWorkspaceAuthService returns an auth service backed by the given repos.
func NewWorkspaceAuthService(
	workspaces workspace.WorkspaceRepository,
	deps workspace.WorkspaceDepRepository,
) *WorkspaceAuthService {
	return &WorkspaceAuthService{workspaces: workspaces, deps: deps}
}

// IsAuthorized returns true when requestorID is permitted to read data from
// targetID. Comparisons are case-insensitive (CD-UKAR-WS-ID-NORMALIZATION):
// stored workspace IDs are historically mixed-case, so a roster alias or a
// stale UKAR_WORKSPACE_ID env var must not trip a false cross-workspace deny.
func (s *WorkspaceAuthService) IsAuthorized(ctx context.Context, requestorID, targetID string) (bool, error) {
	if strings.EqualFold(requestorID, targetID) {
		return true, nil
	}

	// Orchestrator→component: requestor is the declared parent of target.
	// FindByID itself resolves case-insensitively; target.ID carries the
	// stored canonical casing from here on.
	target, err := s.workspaces.FindByID(ctx, targetID)
	if err != nil {
		// Target workspace not found — deny without propagating the lookup error.
		return false, nil
	}
	if strings.EqualFold(target.ParentWorkspaceID, requestorID) {
		return true, nil
	}

	// Explicit dependency link: requestorID → targetID registered via workspace-link.
	depList, err := s.deps.FindDeps(ctx, requestorID)
	if err != nil {
		return false, err
	}
	for _, d := range depList {
		if strings.EqualFold(d.TargetID, targetID) {
			return true, nil
		}
	}

	return false, nil
}
