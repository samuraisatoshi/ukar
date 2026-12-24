//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestPgWorkspaceRepo_VaultRel_RoundTrips (CD-WORKSPACE-VAULTREL-FIELD): VaultRel
// persists and reloads independently of GitRoot/Directory, and an unset
// VaultRel round-trips as an empty string (legacy default preserved).
func TestPgWorkspaceRepo_VaultRel_RoundTrips(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgWorkspaceRepo(pool)

	w, err := workspace.NewWorkspace("WS-VAULTREL-RT", "ws-vaultrel-rt", "/tmp/vaultrel-rt/parent")
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	w.GitRoot = "/tmp/vaultrel-rt/parent/checkout"
	w.VaultRel = "obsidian_vault"
	if err := repo.Save(ctx, w); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindByID(ctx, "WS-VAULTREL-RT")
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.VaultRel != w.VaultRel {
		t.Errorf("VaultRel = %q, want %q", got.VaultRel, w.VaultRel)
	}
	if got.GitRoot != w.GitRoot {
		t.Errorf("GitRoot = %q, want %q (must remain independent of VaultRel)", got.GitRoot, w.GitRoot)
	}
	if got.Directory != w.Directory {
		t.Errorf("Directory = %q, want %q (must remain independent of VaultRel)", got.Directory, w.Directory)
	}

	// Unset VaultRel round-trips as "" — the legacy-default case.
	w2, err := workspace.NewWorkspace("WS-VAULTREL-UNSET", "ws-vaultrel-unset", "/tmp/vaultrel-rt/unset")
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	if err := repo.Save(ctx, w2); err != nil {
		t.Fatalf("Save (unset): %v", err)
	}
	got2, err := repo.FindByID(ctx, "WS-VAULTREL-UNSET")
	if err != nil {
		t.Fatalf("FindByID (unset): %v", err)
	}
	if got2.VaultRel != "" {
		t.Errorf("VaultRel = %q, want empty for a workspace that never set it", got2.VaultRel)
	}
}
