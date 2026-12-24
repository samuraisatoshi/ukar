package workspace

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// GroupRootsResolver resolves the set of filesystem roots (workspace Directories)
// a request's workspace may reach — its whole group (orchestrator + components),
// with the request workspace's OWN Directory first so it anchors relative paths
// in pathsafe.ConfineToGroup (EP-FSGROUP-CORE, CD-FSGRP-C1). It is the runtime
// companion that turns WorkspaceRepository.FindGroupMembers (CD-FSGRP-C3) into the
// ordered root list consumed by the filesystem handlers (EP-FSGROUP-ADOPT). The
// group is the security boundary — only the scratch roots (WithScratchRoots) lie outside it.
type GroupRootsResolver struct {
	workspaces workspace.WorkspaceRepository
	scratch    []string
}

// NewGroupRootsResolver returns a resolver backed by the workspace repo.
func NewGroupRootsResolver(workspaces workspace.WorkspaceRepository) *GroupRootsResolver {
	return &GroupRootsResolver{workspaces: workspaces}
}

// WithScratchRoots adds fixed scratch roots (the OS temp folders) to every answer. It returns the resolver.
// Design: vault 11-Domain-Reference/CD-FILES-SCRATCH-ROOTS-spec.md.
func (r *GroupRootsResolver) WithScratchRoots(roots []string) *GroupRootsResolver {
	r.scratch = append([]string(nil), roots...)
	return r
}

// RootsForWorkspace returns the group's Directories with wsID's own Directory
// first (the primary root). A standalone workspace yields a single root —
// backward-compatible with the former single-root resolver. Members without a
// configured Directory are skipped defensively. It errors when wsID is empty,
// unknown (propagated from FindGroupMembers), or has no Directory of its own.
func (r *GroupRootsResolver) RootsForWorkspace(ctx context.Context, wsID string) ([]string, error) {
	if r == nil || r.workspaces == nil {
		return nil, fmt.Errorf("group roots resolver: not configured")
	}
	if wsID == "" {
		return nil, fmt.Errorf("group roots resolver: workspace_id is required")
	}

	members, err := r.workspaces.FindGroupMembers(ctx, wsID)
	if err != nil {
		return nil, err
	}

	var primary string
	var primaryExternal []string
	others := make([]string, 0, len(members))
	for _, m := range members {
		if m == nil || m.Directory == "" {
			continue
		}
		if m.ID.String() == wsID {
			primary = m.Directory
			for _, ep := range m.ExternalPaths {
				primaryExternal = append(primaryExternal, ep.Path)
			}
			continue
		}
		others = append(others, m.Directory)
	}
	if primary == "" {
		return nil, fmt.Errorf("group roots resolver: workspace %q has no directory", wsID)
	}
	roots := append([]string{primary}, others...)
	// Approved external paths (CD-WORKSPACE-EXTERNAL-PATH-REGISTRY) are additive,
	// scoped to the request workspace's own registrations — they never extend to
	// sibling components/orchestrator automatically.
	// The scratch roots (CD-FILES-SCRATCH-ROOTS) come last: they never anchor a relative path.
	roots = append(roots, primaryExternal...)
	return append(roots, r.scratch...), nil
}
