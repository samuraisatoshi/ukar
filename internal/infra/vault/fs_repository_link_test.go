package vault

import (
	"os"
	"path/filepath"
	"testing"
)

// CD-FSGRP-CONFINE-SYMLINK-ESCAPE: a link inside the vault that points outside it must not let a document
// path reach the outside object, and a vault that is not created yet still resolves its documents.
func TestAbsPath_LinkLeavingTheVault_Refused(t *testing.T) {
	base, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(base, "notes")); err != nil {
		t.Skipf("symbolic links are not available here: %v", err)
	}
	r := &FilesystemVaultRepository{basePath: base}

	if got, err := r.absPath("notes/x.md"); err == nil {
		t.Fatalf("a document path through a link that leaves the vault must be refused, got %q", got)
	}
	if got, err := r.absPath("inside/x.md"); err != nil || got != filepath.Join(base, "inside", "x.md") {
		t.Fatalf("an ordinary document path must still resolve, got %q err=%v", got, err)
	}
}

func TestAbsPath_VaultNotCreatedYet_Resolves(t *testing.T) {
	base := filepath.Join(t.TempDir(), "obsidian-vault")
	r := &FilesystemVaultRepository{basePath: base}

	if got, err := r.absPath("note.md"); err != nil || got != filepath.Join(base, "note.md") {
		t.Fatalf("a first document in a vault that does not exist yet must resolve, got %q err=%v", got, err)
	}
}
