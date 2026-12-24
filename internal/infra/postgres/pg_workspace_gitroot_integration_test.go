//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestPgWorkspaceRepo_GitRoot_RoundTrips (CD-WORKSPACE-GITROOT-FIELD): GitRoot
// persists and reloads correctly through Save/FindByID, independently of
// Directory, and an unset GitRoot round-trips as an empty string (not NULL
// causing a scan error) — same nullStr/COALESCE pattern already proven for
// Description/ADO coords in this same repo.
func TestPgWorkspaceRepo_GitRoot_RoundTrips(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgWorkspaceRepo(pool)

	w, err := workspace.NewWorkspace("WS-GITROOT-RT", "ws-gitroot-rt", "/tmp/gitroot-rt/parent")
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	w.GitRoot = "/tmp/gitroot-rt/parent/checkout"
	if err := repo.Save(ctx, w); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindByID(ctx, "WS-GITROOT-RT")
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.GitRoot != w.GitRoot {
		t.Errorf("GitRoot = %q, want %q", got.GitRoot, w.GitRoot)
	}
	if got.Directory != w.Directory {
		t.Errorf("Directory = %q, want %q (must remain independent of GitRoot)", got.Directory, w.Directory)
	}

	// Unset GitRoot round-trips as "" — the common legacy case.
	w2, err := workspace.NewWorkspace("WS-GITROOT-UNSET", "ws-gitroot-unset", "/tmp/gitroot-rt/unset")
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	if err := repo.Save(ctx, w2); err != nil {
		t.Fatalf("Save (unset): %v", err)
	}
	got2, err := repo.FindByID(ctx, "WS-GITROOT-UNSET")
	if err != nil {
		t.Fatalf("FindByID (unset): %v", err)
	}
	if got2.GitRoot != "" {
		t.Errorf("GitRoot = %q, want empty for a workspace that never set it", got2.GitRoot)
	}
}
