package datahttp

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// CD-FSGRP-CONFINE-SYMLINK-ESCAPE: a link inside the workspace directory that points outside it must not
// let a data path reach the outside object, even though the path is inside the root by text.
func TestProvider_LinkLeavingTheRoot_Refused(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("symbolic links are not available here: %v", err)
	}
	p := newStubProvider(t, root, "")

	if got, err := p.Resolve(context.Background(), "WS1", "link/secret.csv"); err == nil {
		t.Fatalf("a path through a link that leaves the root must be refused, got %q", got)
	}
	if got, err := p.Resolve(context.Background(), "WS1", filepath.Join(root, "link", "secret.csv")); err == nil {
		t.Fatalf("the absolute spelling must be refused too, got %q", got)
	}

	inside, err := p.Resolve(context.Background(), "WS1", "data/ok.csv")
	if err != nil || inside != filepath.Join(root, "data", "ok.csv") {
		t.Fatalf("an ordinary path must still resolve, got %q err=%v", inside, err)
	}
}
