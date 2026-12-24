package vault

import "testing"

// TestAbsPath_confines proves CD-FSGRP-A4: FilesystemVaultRepository.absPath now
// confines to the vault base via pathsafe.ConfineToGroup (single-base
// defense-in-depth) instead of a bare filepath.Join.
func TestAbsPath_confines(t *testing.T) {
	r := &FilesystemVaultRepository{basePath: "/vault/base"}

	if got, err := r.absPath("notes/x.md"); err != nil || got != "/vault/base/notes/x.md" {
		t.Fatalf("relative doc path: got %q err=%v", got, err)
	}
	if got, err := r.absPath("/vault/base/notes/y.md"); err != nil || got != "/vault/base/notes/y.md" {
		t.Fatalf("absolute inside base: got %q err=%v", got, err)
	}
	if _, err := r.absPath("../../etc/passwd"); err == nil {
		t.Error("traversal escaping the vault base must be rejected")
	}
	if _, err := r.absPath("/etc/passwd"); err == nil {
		t.Error("absolute path outside the vault base must be rejected")
	}
}
