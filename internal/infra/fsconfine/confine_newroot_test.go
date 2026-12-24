package fsconfine

import (
	"path/filepath"
	"testing"
)

// A group root that is not created yet (the first document of a new vault) still resolves its paths; Open
// has nothing to open there, and a path that leaves it by text is refused as before.
func TestResolve_RootNotCreatedYet(t *testing.T) {
	root := filepath.Join(t.TempDir(), "obsidian-vault")

	got, err := Resolve([]string{root}, "notes/a.md")
	if err != nil || got != filepath.Join(root, "notes", "a.md") {
		t.Fatalf("Resolve under a root not created yet = %q err=%v", got, err)
	}
	if _, err := Resolve([]string{root}, "../outside.md"); err == nil {
		t.Error("a path that leaves the root by text must be refused")
	}
	if c, err := Open([]string{root}, "a.md"); err == nil {
		_ = c.Close()
		t.Error("Open has no root to open when the root does not exist")
	}
}
