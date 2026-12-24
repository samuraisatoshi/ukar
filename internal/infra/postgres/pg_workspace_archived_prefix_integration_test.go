//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestPgWorkspaceRepo_FindByDirectoryPrefix_ExcludesArchived
// (CD-WORKSPACE-RESOLVER-ARCHIVED-FIX): reproduces the real bug reported via
// A2A (Q002-workspace-gate-binding) with real rows in Postgres. A workspace
// registered as archived with a deeper Directory must never win over an
// active workspace with a shorter Directory for the same path family — the
// bare SQL query (no status filter) picked the archived row because it was
// the longer prefix match.
func TestPgWorkspaceRepo_FindByDirectoryPrefix_ExcludesArchived(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgWorkspaceRepo(pool)

	archived, err := workspace.NewWorkspace("WS-ARCHIVED-PREFIX-CORE", "ws-archived-prefix-core", "/tmp/archived-prefix-rt/project/core")
	if err != nil {
		t.Fatalf("NewWorkspace (archived): %v", err)
	}
	if err := repo.Save(ctx, archived); err != nil {
		t.Fatalf("Save (archived): %v", err)
	}
	if err := archived.Archive(); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if err := repo.Save(ctx, archived); err != nil {
		t.Fatalf("Save (archived, after Archive): %v", err)
	}

	active, err := workspace.NewWorkspace("WS-ARCHIVED-PREFIX-V3", "ws-archived-prefix-v3", "/tmp/archived-prefix-rt/project")
	if err != nil {
		t.Fatalf("NewWorkspace (active): %v", err)
	}
	if err := repo.Save(ctx, active); err != nil {
		t.Fatalf("Save (active): %v", err)
	}

	path := "/tmp/archived-prefix-rt/project/core/.ukar/worktrees/W-047-T06/adapters/howrun/process_lifecycle_test.go"
	got, err := repo.FindByDirectoryPrefix(ctx, path)
	if err != nil {
		t.Fatalf("FindByDirectoryPrefix: %v", err)
	}
	if got == nil {
		t.Fatal("FindByDirectoryPrefix returned nil, want the active ancestor workspace")
	}
	if got.ID.String() != "WS-ARCHIVED-PREFIX-V3" {
		t.Errorf("FindByDirectoryPrefix = %q, want %q (archived workspace with deeper Directory must not win)",
			got.ID.String(), "WS-ARCHIVED-PREFIX-V3")
	}

	// Sanity: when ONLY the archived workspace's directory matches (no active
	// ancestor at all), FindByDirectoryPrefix must return nil — it is the
	// resolver's job (not this repo method) to surface the archived match as a
	// visible, non-auto-resolved candidate.
	onlyArchivedPath := "/tmp/archived-prefix-rt/project/core/some/other/file.go"
	if err := active.Archive(); err != nil {
		t.Fatalf("Archive (active, to isolate the only-archived case): %v", err)
	}
	if err := repo.Save(ctx, active); err != nil {
		t.Fatalf("Save (active, after Archive): %v", err)
	}
	got2, err := repo.FindByDirectoryPrefix(ctx, onlyArchivedPath)
	if err != nil {
		t.Fatalf("FindByDirectoryPrefix (only-archived case): %v", err)
	}
	if got2 != nil {
		t.Errorf("FindByDirectoryPrefix = %q, want nil when every matching workspace is archived", got2.ID.String())
	}
}
