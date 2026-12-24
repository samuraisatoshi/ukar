package handoff

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/fsconfine"
)

// CD-FSGRP-CONFINE-SYMLINK-ESCAPE: a handoff file name that is a link to somewhere outside the handoff
// directory must not be written through.
func TestSafePath_LinkLeavingTheBase_Refused(t *testing.T) {
	base, outside := t.TempDir(), t.TempDir()
	target := filepath.Join(outside, "target.json")
	if err := os.Symlink(target, filepath.Join(base, "evil.json")); err != nil {
		t.Skipf("symbolic links are not available here: %v", err)
	}
	r, err := NewFilesystemRepository(base)
	if err != nil {
		t.Fatalf("NewFilesystemRepository: %v", err)
	}

	got, err := r.safePath("evil.json")
	if err == nil {
		t.Fatalf("a name that is a link leaving the base must be refused, got %q", got)
	}
	if !errors.Is(err, fsconfine.ErrEscapesRoot) {
		t.Errorf("error = %v, want fsconfine.ErrEscapesRoot", err)
	}
	if _, statErr := os.Lstat(target); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("the outside target must not have been created, lstat err=%v", statErr)
	}

	if ok, err := r.safePath("fine.json"); err != nil || ok != filepath.Join(r.basePath, "fine.json") {
		t.Errorf("an ordinary name must still resolve, got %q err=%v", ok, err)
	}
}
