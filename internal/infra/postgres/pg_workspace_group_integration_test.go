//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestPgWorkspaceRepo_FindGroupMembers exercises CD-FSGRP-C3: given any member of
// a group, FindGroupMembers returns the orchestrator + all components, unioning
// the workspace_deps graph with the parent_id column, orchestrator first, and a
// standalone workspace resolves to a group of one. A workspace outside the group
// must never appear.
func TestPgWorkspaceRepo_FindGroupMembers(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgWorkspaceRepo(pool)

	save := func(id, dir string, typ workspace.WorkspaceType, parent string) {
		t.Helper()
		w, err := workspace.NewWorkspace(id, id, dir)
		if err != nil {
			t.Fatalf("NewWorkspace(%s): %v", id, err)
		}
		w.WorkspaceType = typ
		w.ParentWorkspaceID = parent
		if err := repo.Save(ctx, w); err != nil {
			t.Fatalf("Save(%s): %v", id, err)
		}
	}

	// Group ORCH: orchestrator + two components. COMP1 is linked BOTH via a
	// workspace_deps edge AND parent_id; COMP2 ONLY via parent_id — proving the
	// reconciliation (a member reachable by just one of the two sources).
	save("GRP-ORCH", "/tmp/fsgrp/orch", workspace.TypeOrchestrator, "")
	save("GRP-COMP1", "/tmp/fsgrp/c1", workspace.TypeComponent, "GRP-ORCH")
	save("GRP-COMP2", "/tmp/fsgrp/c2", workspace.TypeComponent, "GRP-ORCH")
	if err := repo.SaveDep(ctx, workspace.WorkspaceDep{
		SourceID: "GRP-ORCH", TargetID: "GRP-COMP1", DepType: "component",
	}); err != nil {
		t.Fatalf("SaveDep: %v", err)
	}

	// An unrelated standalone workspace in no group.
	save("FSGRP-SOLO", "/tmp/fsgrp/solo", workspace.TypeStandalone, "")

	idset := func(ms []*workspace.Workspace) map[string]bool {
		m := make(map[string]bool, len(ms))
		for _, w := range ms {
			m[w.ID.String()] = true
		}
		return m
	}

	// From a component: sees the whole group, never the outsider.
	ms, err := repo.FindGroupMembers(ctx, "GRP-COMP1")
	if err != nil {
		t.Fatalf("FindGroupMembers(COMP1): %v", err)
	}
	if len(ms) != 3 {
		t.Fatalf("component group: want 3 members, got %d (%v)", len(ms), idset(ms))
	}
	if ms[0].ID.String() != "GRP-ORCH" {
		t.Errorf("orchestrator must be first, got %s", ms[0].ID.String())
	}
	got := idset(ms)
	for _, want := range []string{"GRP-ORCH", "GRP-COMP1", "GRP-COMP2"} {
		if !got[want] {
			t.Errorf("group of COMP1 missing %s (got %v)", want, got)
		}
	}
	if got["FSGRP-SOLO"] {
		t.Error("standalone outsider must NOT be in the group")
	}

	// From the orchestrator: identical group.
	ms, err = repo.FindGroupMembers(ctx, "GRP-ORCH")
	if err != nil {
		t.Fatalf("FindGroupMembers(ORCH): %v", err)
	}
	if len(ms) != 3 {
		t.Errorf("orchestrator group: want 3, got %d (%v)", len(ms), idset(ms))
	}

	// Standalone: group of one (self only).
	ms, err = repo.FindGroupMembers(ctx, "FSGRP-SOLO")
	if err != nil {
		t.Fatalf("FindGroupMembers(SOLO): %v", err)
	}
	if len(ms) != 1 || ms[0].ID.String() != "FSGRP-SOLO" {
		t.Errorf("standalone group must be [self], got %v", idset(ms))
	}

	// Unknown workspace: ErrNotFound surfaced (not a silent empty group).
	if _, err := repo.FindGroupMembers(ctx, "NO-SUCH-WS"); err == nil {
		t.Error("FindGroupMembers of an unknown workspace must error")
	}
}
