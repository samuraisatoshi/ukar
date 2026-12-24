package workspace

import (
	"context"
	"errors"
)

// ErrNotFound is returned by WorkspaceRepository when a workspace does not exist.
var ErrNotFound = errors.New("workspace: not found")

// ErrComponentRequiresParent is returned by ValidateGitConfig when a
// component workspace has no ParentWorkspaceID — a client validation error,
// not a server failure (CD-WORKSPACE-UPDATE-COMPONENT-500-MAPPING).
var ErrComponentRequiresParent = errors.New("component workspace requires a parent workspace id")

// ErrParentNotOrchestrator is returned when a parent_workspace_id resolves to
// a workspace whose WorkspaceType is not orchestrator — only an orchestrator
// may have components (CD-WORKSPACE-COMPONENT-PARENT-FIELD).
var ErrParentNotOrchestrator = errors.New("parent workspace must be of type orchestrator")

// ErrSelfParent is returned when parent_workspace_id equals the workspace's
// own id, which would create a trivial cycle in the orchestrator/component
// hierarchy (CD-WORKSPACE-COMPONENT-PARENT-FIELD).
var ErrSelfParent = errors.New("workspace cannot be its own parent")

// WorkspaceRepository defines persistence for Workspace aggregates.
type WorkspaceRepository interface {
	FindByID(ctx context.Context, id string) (*Workspace, error)
	FindByDirectory(ctx context.Context, dir string) (*Workspace, error)
	List(ctx context.Context, status string) ([]*Workspace, error)
	Save(ctx context.Context, w *Workspace) error
	Delete(ctx context.Context, id string) error
	// DeleteChecked atomically re-checks dependents and deletes id in a single
	// transaction, unless force is true (CD-WORKSPACE-DELETE). When force is
	// false and any dependent category is non-zero, returns those non-zero
	// counts WITHOUT deleting (nil error, non-nil/non-empty map = blocked).
	// force=true skips the check and deletes unconditionally.
	DeleteChecked(ctx context.Context, id string, force bool) (map[string]int, error)
	// FindByDirectoryPrefix returns the workspace whose Directory is the longest
	// prefix of absPath. Returns nil, nil when no workspace owns the path.
	FindByDirectoryPrefix(ctx context.Context, absPath string) (*Workspace, error)
	// Search returns workspaces whose id or name contains q (case-insensitive).
	Search(ctx context.Context, q string) ([]*Workspace, error)
	// FindGroupMembers returns the orchestrator plus every component workspace of
	// the group that workspaceID belongs to (EP-FSGROUP-CORE, CD-FSGRP-C3). The
	// orchestrator is resolved via GovernanceScope (a component resolves to its
	// parent; a standalone/orchestrator to itself). Membership is the union of the
	// workspace_deps graph (dep_type component/orchestrates) and parent_id — the
	// two redundant hierarchy sources are reconciled as a superset so no legitimate
	// member is dropped. Results are deduplicated with the orchestrator first. A
	// standalone workspace's group is itself. Dangling references are skipped.
	FindGroupMembers(ctx context.Context, workspaceID string) ([]*Workspace, error)
}

// WorkspaceDep represents a directed dependency between two workspaces.
type WorkspaceDep struct {
	ID          int
	SourceID    string
	TargetID    string
	DepType     string
	Description string
}

// WorkspaceDepRepository defines persistence for workspace dependency relationships.
type WorkspaceDepRepository interface {
	FindDeps(ctx context.Context, sourceID string) ([]WorkspaceDep, error)
	FindDependents(ctx context.Context, targetID string) ([]WorkspaceDep, error)
	SaveDep(ctx context.Context, dep WorkspaceDep) error
	DeleteDep(ctx context.Context, sourceID, targetID string) error
}
