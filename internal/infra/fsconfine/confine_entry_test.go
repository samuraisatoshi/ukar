package fsconfine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// CD-FSGRP-LINK-ENTRY-FIX: Open and OpenMove address the entry itself. A link in the last path
// component is the entry that unlink and rename act on, so it is not followed.

func linkEntryFixture(t *testing.T) (root, outside string) {
	t.Helper()
	root, outside = t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "real.txt"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.txt", filepath.Join(root, "alias")); err != nil {
		t.Skipf("symbolic links are not available here: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "out")); err != nil {
		t.Fatal(err)
	}
	return root, outside
}

func TestOpen_LastComponentLinkInside_AddressesTheLink(t *testing.T) {
	root, _ := linkEntryFixture(t)

	c, err := Open([]string{root}, "alias")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer c.Close()
	if c.Rel != "alias" {
		t.Fatalf("Rel = %q, want the link's own name alias", c.Rel)
	}
	if err := c.Root.Remove(c.Rel); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "alias")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the link must be gone, lstat err=%v", err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "real.txt")); err != nil || string(got) != "data" {
		t.Errorf("the file the link pointed to must be untouched, got %q err=%v", got, err)
	}
}

func TestOpen_LastComponentLinkLeavingTheRoot_AddressesTheLink(t *testing.T) {
	root, outside := linkEntryFixture(t)

	c, err := Open([]string{root}, "out")
	if err != nil {
		t.Fatalf("a link that points outside is itself an entry inside the root, got %v", err)
	}
	defer c.Close()
	if c.Rel != "out" {
		t.Fatalf("Rel = %q, want out", c.Rel)
	}
	if err := c.Root.Remove(c.Rel); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("the directory outside must be untouched: %v", err)
	}
}

func TestOpen_EarlierComponentLinkLeavingTheRoot_StillRefused(t *testing.T) {
	root, _ := linkEntryFixture(t)

	if c, err := Open([]string{root}, "out/victim.txt"); err == nil {
		_ = c.Close()
		t.Fatal("a link in an earlier component that leaves the root must be refused")
	} else if !errors.Is(err, ErrEscapesRoot) {
		t.Errorf("error = %v, want ErrEscapesRoot", err)
	}
}

func TestOpen_TheRootItselfIsNotAnEntry(t *testing.T) {
	root, _ := linkEntryFixture(t)

	if c, err := Open([]string{root}, root); err == nil {
		_ = c.Close()
		t.Fatal("the group root itself must not be named as an entry to remove")
	}
}

func TestOpenMove_LinkEnds_AddressTheLinks(t *testing.T) {
	root, _ := linkEntryFixture(t)

	c, relTo, err := OpenMove([]string{root}, "alias", "out")
	if err != nil {
		t.Fatalf("OpenMove: %v", err)
	}
	defer c.Close()
	if c.Rel != "alias" || relTo != "out" {
		t.Fatalf("from=%q to=%q, want the links' own names alias and out", c.Rel, relTo)
	}
}
