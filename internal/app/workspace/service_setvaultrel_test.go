package workspace_test

import (
	"context"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
)

// TestSetVaultRel_ValidRelativePath_Persists: a plain relative path is
// accepted and persisted, independent of GitRoot/Directory.
func TestSetVaultRel_ValidRelativePath_Persists(t *testing.T) {
	repo := newGetInfoRepo(t, "WS-VR-A", "/some/dir")
	svc := appworkspace.NewWorkspaceService(repo, nil)

	got, err := svc.SetVaultRel(context.Background(), "WS-VR-A", "obsidian_vault")
	if err != nil {
		t.Fatalf("SetVaultRel: %v", err)
	}
	if got.VaultRel != "obsidian_vault" {
		t.Errorf("VaultRel = %q, want %q", got.VaultRel, "obsidian_vault")
	}

	reloaded, err := repo.FindByID(context.Background(), "WS-VR-A")
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if reloaded.VaultRel != "obsidian_vault" {
		t.Errorf("persisted VaultRel = %q, want %q", reloaded.VaultRel, "obsidian_vault")
	}
}

// TestSetVaultRel_AbsolutePath_Rejected: an absolute path is rejected and not persisted.
func TestSetVaultRel_AbsolutePath_Rejected(t *testing.T) {
	repo := newGetInfoRepo(t, "WS-VR-B", "/some/dir")
	svc := appworkspace.NewWorkspaceService(repo, nil)

	if _, err := svc.SetVaultRel(context.Background(), "WS-VR-B", "/etc/passwd"); err == nil {
		t.Fatal("SetVaultRel: want error for absolute path, got nil")
	}
	reloaded, err := repo.FindByID(context.Background(), "WS-VR-B")
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if reloaded.VaultRel != "" {
		t.Errorf("VaultRel must not be persisted on validation failure; got %q", reloaded.VaultRel)
	}
}

// TestSetVaultRel_DotDotEscape_Rejected: a path containing ".." is rejected.
func TestSetVaultRel_DotDotEscape_Rejected(t *testing.T) {
	repo := newGetInfoRepo(t, "WS-VR-C", "/some/dir")
	svc := appworkspace.NewWorkspaceService(repo, nil)

	if _, err := svc.SetVaultRel(context.Background(), "WS-VR-C", "../outside"); err == nil {
		t.Fatal("SetVaultRel: want error for path containing '..', got nil")
	}
}

// TestSetVaultRel_EmptyString_Clears: passing "" clears a previously-set VaultRel.
func TestSetVaultRel_EmptyString_Clears(t *testing.T) {
	repo := newGetInfoRepo(t, "WS-VR-D", "/some/dir")
	svc := appworkspace.NewWorkspaceService(repo, nil)

	if _, err := svc.SetVaultRel(context.Background(), "WS-VR-D", "obsidian_vault"); err != nil {
		t.Fatalf("SetVaultRel(set): %v", err)
	}
	got, err := svc.SetVaultRel(context.Background(), "WS-VR-D", "")
	if err != nil {
		t.Fatalf("SetVaultRel(clear): %v", err)
	}
	if got.VaultRel != "" {
		t.Errorf("VaultRel = %q, want empty after clearing", got.VaultRel)
	}
}
