package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// FindGroupMembers returns the orchestrator + all component workspaces of the
// group that workspaceID belongs to (EP-FSGROUP-CORE, CD-FSGRP-C3). It resolves
// the orchestrator via workspace.GovernanceScope, then unions two redundant
// hierarchy sources — the workspace_deps graph (dep_type component/orchestrates)
// and the parent_id column — so a divergence between them never drops a member.
// The orchestrator is always first; the rest keep a deterministic order (deps in
// query order, then parent_id children ordered by id). Dangling references
// (an edge/parent pointing at a deleted workspace) are skipped, not fatal.
func (r *PgWorkspaceRepo) FindGroupMembers(ctx context.Context, workspaceID string) ([]*workspace.Workspace, error) {
	self, err := r.FindByID(ctx, workspaceID)
	if err != nil {
		return nil, err // wraps workspace.ErrNotFound for an unknown id
	}
	orchID := workspace.GovernanceScope(self.WorkspaceType, self.ParentWorkspaceID, self.ID.String())

	// Collect member ids, orchestrator first, deduplicated.
	seen := map[string]bool{orchID: true}
	ids := []string{orchID}

	// (a) workspace_deps: orchestrator → component/orchestrates edges (the path
	// BuildTree uses to derive the tree).
	deps, err := r.FindDeps(ctx, orchID)
	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.FindGroupMembers: deps: %w", err)
	}
	for _, d := range deps {
		if d.DepType != "component" && d.DepType != "orchestrates" {
			continue
		}
		if !seen[d.TargetID] {
			seen[d.TargetID] = true
			ids = append(ids, d.TargetID)
		}
	}

	// (b) parent_id reconciliation: workspaces whose parent points at the
	// orchestrator. Collected fully before any further pool use so the rows are
	// closed before the per-member FindByID loads below.
	rows, err := r.pool.Query(ctx, `SELECT id FROM workspaces WHERE parent_id=$1 ORDER BY id`, orchID)
	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.FindGroupMembers: children: %w", err)
	}
	var childIDs []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			rows.Close()
			return nil, fmt.Errorf("pg_workspace_repo.FindGroupMembers: scan child: %w", scanErr)
		}
		childIDs = append(childIDs, id)
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, fmt.Errorf("pg_workspace_repo.FindGroupMembers: children rows: %w", rows.Err())
	}
	for _, id := range childIDs {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}

	// Load each member; skip dangling references rather than failing the group.
	members := make([]*workspace.Workspace, 0, len(ids))
	for _, id := range ids {
		w, err := r.FindByID(ctx, id)
		if err != nil {
			if errors.Is(err, workspace.ErrNotFound) {
				continue
			}
			return nil, fmt.Errorf("pg_workspace_repo.FindGroupMembers: load %s: %w", id, err)
		}
		members = append(members, w)
	}
	return members, nil
}
