package raghttp

import "testing"

// TestBuildReindexArgs_NoVaultRel_LegacyDefaultPreserved: when a workspace
// has no VaultRel set, --vault-rel is never appended, so the script keeps
// its own legacy default ("obsidian-vault") — regression guard for CD-
// WORKSPACE-VAULTREL-FIELD.
func TestBuildReindexArgs_NoVaultRel_LegacyDefaultPreserved(t *testing.T) {
	args := buildReindexArgs("WS-A", "/repo", "", nil)
	for _, a := range args {
		if a == "--vault-rel" {
			t.Fatalf("--vault-rel must not be appended when VaultRel is empty; args=%v", args)
		}
	}
}

// TestBuildReindexArgs_VaultRelSet_Appended: a set VaultRel is passed through
// as --vault-rel.
func TestBuildReindexArgs_VaultRelSet_Appended(t *testing.T) {
	args := buildReindexArgs("WS-A", "/repo", "obsidian_vault", nil)
	found := false
	for i, a := range args {
		if a == "--vault-rel" {
			found = true
			if i+1 >= len(args) || args[i+1] != "obsidian_vault" {
				t.Fatalf("--vault-rel value = %v, want obsidian_vault; args=%v", args, args)
			}
		}
	}
	if !found {
		t.Fatalf("--vault-rel missing from args=%v", args)
	}
}

// TestBuildReindexArgs_FilesAndVaultRel_BothPresent confirms the two flags
// coexist correctly for a delta reindex against a custom vault path.
func TestBuildReindexArgs_FilesAndVaultRel_BothPresent(t *testing.T) {
	args := buildReindexArgs("WS-A", "/repo", "obsidian_vault", []string{"a.md", "b.md"})
	hasVaultRel, hasFiles := false, false
	for _, a := range args {
		if a == "--vault-rel" {
			hasVaultRel = true
		}
		if a == "--files" {
			hasFiles = true
		}
	}
	if !hasVaultRel || !hasFiles {
		t.Fatalf("expected both --vault-rel and --files present; args=%v", args)
	}
}
