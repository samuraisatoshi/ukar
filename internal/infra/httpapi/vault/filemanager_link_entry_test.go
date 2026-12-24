package vaulthttp

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// CD-FSGRP-LINK-ENTRY-FIX: when the last component of a path is a link, delete and move act on the
// link itself, for a link that points inside the workspace and for one that points outside it.

// entryFixture is a workspace root with real.txt, a link alias to it, and the link fixture of the
// confinement tests (link to a directory outside, victim.txt in it).
func entryFixture(t *testing.T) linkFixture {
	t.Helper()
	fx := newLinkFixture(t)
	if err := os.WriteFile(filepath.Join(fx.root, "real.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.txt", filepath.Join(fx.root, "alias")); err != nil {
		t.Fatal(err)
	}
	return fx
}

func wantLink(t *testing.T, path string) {
	t.Helper()
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("%s must be a link, lstat err=%v", path, err)
	}
}

func TestFileManagerDelete_linkToFileInside_removesTheLinkOnly(t *testing.T) {
	fx := entryFixture(t)
	mux := writeMux(t, fx.root, nil)

	wantStatus(t, postJSON(mux, "/tools/file.delete", `{"path":"alias"}`, ""), http.StatusOK)
	wantAbsent(t, filepath.Join(fx.root, "alias"))
	wantFile(t, filepath.Join(fx.root, "real.txt"), "keep")
}

func TestFileManagerDelete_linkLeavingTheRoot_removesTheLinkOnly(t *testing.T) {
	fx := entryFixture(t)
	mux := writeMux(t, fx.root, nil)

	wantStatus(t, postJSON(mux, "/tools/file.delete", `{"path":"link"}`, ""), http.StatusOK)
	wantAbsent(t, filepath.Join(fx.root, "link"))
	wantFile(t, fx.victim, "keep")
}

func TestFileManagerMove_linkToFileInside_renamesTheLinkOnly(t *testing.T) {
	fx := entryFixture(t)
	mux := writeMux(t, fx.root, nil)

	wantStatus(t, postJSON(mux, "/tools/file.move", `{"from":"alias","to":"alias2"}`, ""), http.StatusOK)
	wantAbsent(t, filepath.Join(fx.root, "alias"))
	wantLink(t, filepath.Join(fx.root, "alias2"))
	wantFile(t, filepath.Join(fx.root, "real.txt"), "keep")
}

func TestFileManagerMove_linkLeavingTheRoot_renamesTheLinkOnly(t *testing.T) {
	fx := entryFixture(t)
	mux := writeMux(t, fx.root, nil)

	wantStatus(t, postJSON(mux, "/tools/file.move", `{"from":"link","to":"renamed-link"}`, ""), http.StatusOK)
	wantAbsent(t, filepath.Join(fx.root, "link"))
	wantLink(t, filepath.Join(fx.root, "renamed-link"))
	wantFile(t, fx.victim, "keep")
}

func TestFileManagerMove_destinationLinkInside_replacesTheLink(t *testing.T) {
	fx := entryFixture(t)
	mux := writeMux(t, fx.root, nil)
	src := filepath.Join(fx.root, "src.txt")
	if err := os.WriteFile(src, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}

	wantStatus(t, postJSON(mux, "/tools/file.move", `{"from":"src.txt","to":"alias"}`, ""), http.StatusOK)
	wantFile(t, filepath.Join(fx.root, "alias"), "mine")
	if fi, err := os.Lstat(filepath.Join(fx.root, "alias")); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("alias must now be the moved file, not a link, lstat err=%v", err)
	}
	wantFile(t, filepath.Join(fx.root, "real.txt"), "keep")
}

func TestFileManagerMove_destinationLinkLeavingTheRoot_replacesTheLink(t *testing.T) {
	fx := entryFixture(t)
	mux := writeMux(t, fx.root, nil)
	src := filepath.Join(fx.root, "src.txt")
	if err := os.WriteFile(src, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fx.victim, filepath.Join(fx.root, "dst")); err != nil {
		t.Fatal(err)
	}

	wantStatus(t, postJSON(mux, "/tools/file.move", `{"from":"src.txt","to":"dst"}`, ""), http.StatusOK)
	wantFile(t, filepath.Join(fx.root, "dst"), "mine")
	if fi, err := os.Lstat(filepath.Join(fx.root, "dst")); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("dst must now be the moved file, not a link, lstat err=%v", err)
	}
	wantFile(t, fx.victim, "keep")
}
