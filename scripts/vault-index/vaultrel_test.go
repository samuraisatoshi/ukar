package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWalkVault_DefaultVaultDir_FindsMarkdownUnderObsidianVault: passing the
// legacy default ("obsidian-vault") preserves pre-CD-WORKSPACE-VAULTREL-FIELD
// behavior.
func TestWalkVault_DefaultVaultDir_FindsMarkdownUnderObsidianVault(t *testing.T) {
	root := t.TempDir()
	vaultDir := filepath.Join(root, defaultVaultDir)
	if err := os.MkdirAll(vaultDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeMD(t, filepath.Join(vaultDir, "note.md"), "# Hello\nbody")

	docs, err := walkVault(root, defaultVaultDir)
	if err != nil {
		t.Fatalf("walkVault: %v", err)
	}
	if len(docs) != 1 {
		t.Fatalf("len(docs) = %d, want 1", len(docs))
	}
}

// TestWalkVault_OverrideVaultRel_FindsMarkdownUnderCustomDir: a workspace
// with VaultRel="obsidian_vault" (underscore, a real UKAR-CLI-V3 mismatch)
// must be walked instead of the hardcoded default.
func TestWalkVault_OverrideVaultRel_FindsMarkdownUnderCustomDir(t *testing.T) {
	root := t.TempDir()
	customDir := filepath.Join(root, "obsidian_vault")
	if err := os.MkdirAll(customDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeMD(t, filepath.Join(customDir, "note.md"), "# Hello\nbody")

	// The default location must NOT be walked when an override is given.
	docs, err := walkVault(root, "obsidian_vault")
	if err != nil {
		t.Fatalf("walkVault: %v", err)
	}
	if len(docs) != 1 {
		t.Fatalf("len(docs) = %d, want 1", len(docs))
	}
}

// TestWalkVault_OverrideVaultRel_DoesNotFallBackToDefault confirms an
// override that doesn't exist errors out instead of silently falling back to
// the legacy default directory (fail loud, never guess the wrong vault).
func TestWalkVault_OverrideVaultRel_DoesNotFallBackToDefault(t *testing.T) {
	root := t.TempDir()
	// Only the legacy default dir exists; a custom vault-rel override that
	// doesn't exist must not accidentally pick it up.
	defaultDir := filepath.Join(root, defaultVaultDir)
	if err := os.MkdirAll(defaultDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeMD(t, filepath.Join(defaultDir, "note.md"), "# Hello\nbody")

	docs, err := walkVault(root, "obsidian_vault")
	if err == nil {
		t.Fatalf("walkVault: want error for a vault-rel override that doesn't exist, got docs=%v", docs)
	}
}

func TestWalkVault_OverrideVaultRel_ExcludesSiblingVault(t *testing.T) {
	root := t.TempDir()
	configured := filepath.Join(root, "obsidian_vault")
	sibling := filepath.Join(root, defaultVaultDir)
	if err := os.MkdirAll(configured, 0o755); err != nil {
		t.Fatalf("mkdir configured vault: %v", err)
	}
	if err := os.MkdirAll(sibling, 0o755); err != nil {
		t.Fatalf("mkdir sibling vault: %v", err)
	}
	writeMD(t, filepath.Join(configured, "official.md"), "# Official")
	writeMD(t, filepath.Join(sibling, "sentinel.md"), "# Must not index")

	docs, err := walkVault(root, "obsidian_vault")
	if err != nil {
		t.Fatalf("walkVault: %v", err)
	}
	if len(docs) != 1 || docs[0].Source != "official.md" {
		t.Fatalf("docs = %#v, want only official.md", docs)
	}
}

func writeMD(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
