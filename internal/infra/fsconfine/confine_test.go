package fsconfine

// confine_test.go — symbolic-link-safe confinement (CD-FSGRP-CONFINE-SYMLINK-ESCAPE;
// vault 12-Scope-Docs/CD-FSGRP-CONFINE-SYMLINK-ESCAPE.md). Real files, real links, zero mocks.

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/pathsafe"
)

type tree struct {
	base, root, root2, outside string
}

// newTree builds base/{root,root2,outside}; outside holds the victim files a link must not reach.
func newTree(t *testing.T) tree {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on windows")
	}
	base := t.TempDir()
	tr := tree{base: base, root: filepath.Join(base, "root"), root2: filepath.Join(base, "root2"), outside: filepath.Join(base, "outside")}
	for _, d := range []string{tr.root, tr.root2, tr.outside, filepath.Join(tr.root, "a"), filepath.Join(tr.root, "d")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(tr.root, "a", "b.txt"), "inside")
	write(t, filepath.Join(tr.root, "d", "file.txt"), "inside d")
	write(t, filepath.Join(tr.outside, "secret.txt"), "outside")
	write(t, filepath.Join(tr.outside, "file.txt"), "victim")
	return tr
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, target, name string) {
	t.Helper()
	if err := os.Symlink(target, name); err != nil {
		t.Fatal(err)
	}
}

func TestResolve_RefusesALinkedDirectoryThatLeavesTheRoot(t *testing.T) {
	tr := newTree(t)
	link(t, tr.outside, filepath.Join(tr.root, "escape"))
	p := filepath.Join(tr.root, "escape", "secret.txt")

	if _, err := pathsafe.ConfineToGroup([]string{tr.root}, p); err != nil {
		t.Fatalf("the old lexical check is expected to accept this path (that is the gap): %v", err)
	}
	if _, err := Resolve([]string{tr.root}, p); !errors.Is(err, ErrEscapesRoot) {
		t.Errorf("a link that leaves the root must be refused with ErrEscapesRoot, got %v", err)
	}
}

func TestResolve_RefusesADanglingLinkThatPointsOutside(t *testing.T) {
	tr := newTree(t)
	link(t, filepath.Join(tr.outside, "not-yet.txt"), filepath.Join(tr.root, "dangling"))
	if _, err := Resolve([]string{tr.root}, filepath.Join(tr.root, "dangling")); !errors.Is(err, ErrEscapesRoot) {
		t.Errorf("a dangling link to a place outside would let a create write outside: want ErrEscapesRoot, got %v", err)
	}
}

func TestResolve_KeepsOrdinaryPathsWorking(t *testing.T) {
	tr := newTree(t)
	for _, p := range []string{
		filepath.Join(tr.root, "a", "b.txt"),              // exists
		filepath.Join(tr.root, "new", "deep", "file.txt"), // not created yet: judged by its nearest existing parent
		"a/b.txt", // relative: anchored to the primary root
		filepath.Join(tr.root, "a", "..", "d", "file.txt"), // dot-dot that stays inside
	} {
		got, err := Resolve([]string{tr.root}, p)
		if err != nil {
			t.Errorf("%s must be accepted: %v", p, err)
			continue
		}
		if !filepath.IsAbs(got) {
			t.Errorf("%s: the answer must be the caller's absolute path, got %q", p, got)
		}
	}
}

func TestResolve_KeepsRootsReachedThroughALinkWorking(t *testing.T) {
	tr := newTree(t)
	rootLink := filepath.Join(tr.base, "rootlink")
	link(t, tr.root, rootLink)
	if _, err := Resolve([]string{rootLink}, filepath.Join(rootLink, "a", "b.txt")); err != nil {
		t.Errorf("a registered root that is itself a link must keep working: %v", err)
	}
}

func TestResolve_KeepsALinkInsideTheRootWorking(t *testing.T) {
	tr := newTree(t)
	link(t, "a", filepath.Join(tr.root, "inner"))
	if _, err := Resolve([]string{tr.root}, filepath.Join(tr.root, "inner", "b.txt")); err != nil {
		t.Errorf("a link that stays inside the root must keep working: %v", err)
	}
}

func TestResolve_AllowsALinkIntoAnotherGroupRoot(t *testing.T) {
	tr := newTree(t)
	write(t, filepath.Join(tr.root2, "x.txt"), "in root2")
	link(t, tr.root2, filepath.Join(tr.root, "to2"))
	if _, err := Resolve([]string{tr.root, tr.root2}, filepath.Join(tr.root, "to2", "x.txt")); err != nil {
		t.Errorf("the group is one trust unit, a link into another group root is allowed: %v", err)
	}
}

func TestResolve_StillRefusesLexicalEscapes(t *testing.T) {
	tr := newTree(t)
	if _, err := Resolve([]string{tr.root}, filepath.Join(tr.root, "..", "outside", "secret.txt")); err == nil {
		t.Error("a dot-dot escape must still be refused")
	}
}

func TestOpen_GivesARootAndTheNameRelativeToIt(t *testing.T) {
	tr := newTree(t)
	c, err := Open([]string{tr.root}, filepath.Join(tr.root, "a", "b.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Rel != filepath.Join("a", "b.txt") {
		t.Errorf("Rel = %q, want a/b.txt", c.Rel)
	}
	if err := c.Root.Remove(c.Rel); err != nil {
		t.Fatalf("removing through the root must work: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tr.root, "a", "b.txt")); !os.IsNotExist(err) {
		t.Errorf("the file must be gone, stat err = %v", err)
	}
}

// The race: a directory inside the root is replaced by a link to the outside AFTER the path was
// resolved and BEFORE the operation runs. The root refuses it, and the outside file survives.
func TestOpen_ASwapBetweenResolveAndUseCannotRedirectTheOperation(t *testing.T) {
	tr := newTree(t)
	c, err := Open([]string{tr.root}, filepath.Join(tr.root, "d", "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if err := os.Rename(filepath.Join(tr.root, "d"), filepath.Join(tr.root, "d.moved")); err != nil {
		t.Fatal(err)
	}
	link(t, tr.outside, filepath.Join(tr.root, "d")) // outside/file.txt is the victim

	if err := c.Root.Remove(c.Rel); err == nil {
		t.Error("the root must refuse a component that now leaves it")
	}
	if b, err := os.ReadFile(filepath.Join(tr.outside, "file.txt")); err != nil || string(b) != "victim" {
		t.Errorf("the file outside the root must be untouched, got %q err=%v", b, err)
	}

	if err := c.Root.Rename(c.Rel, filepath.Join("d", "moved.txt")); err == nil {
		t.Error("a move through the swapped link must be refused as well")
	}
	if _, err := os.Stat(filepath.Join(tr.outside, "moved.txt")); !os.IsNotExist(err) {
		t.Errorf("nothing may be created outside the root, stat err = %v", err)
	}
}

func TestOpenMove_RefusesAMoveBetweenDifferentGroupRoots(t *testing.T) {
	tr := newTree(t)
	roots := []string{tr.root, tr.root2}

	if _, _, err := OpenMove(roots, filepath.Join(tr.root, "a", "b.txt"), filepath.Join(tr.root2, "b.txt")); !errors.Is(err, ErrCrossRoot) {
		t.Errorf("a move between two group roots must be refused with ErrCrossRoot, got %v", err)
	}

	c, toRel, err := OpenMove(roots, filepath.Join(tr.root, "a", "b.txt"), filepath.Join(tr.root, "d", "moved.txt"))
	if err != nil {
		t.Fatalf("a move inside one root must work: %v", err)
	}
	defer c.Close()
	if err := c.Root.Rename(c.Rel, toRel); err != nil {
		t.Fatalf("rename through the root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tr.root, "d", "moved.txt")); err != nil {
		t.Errorf("the moved file must exist: %v", err)
	}
}
