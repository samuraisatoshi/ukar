package vaulthttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// CD-FSGRP-CONFINE-SYMLINK-ESCAPE: a link inside a workspace root that points outside it must not let a
// delete, move or write reach the outside object, and a header naming an unknown workspace must not write
// into the base path.

// linkFixture is a workspace root with a link in it that points at a directory outside the root.
type linkFixture struct{ root, outside, victim string }

func newLinkFixture(t *testing.T) linkFixture {
	t.Helper()
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("symbolic links are not available here: %v", err)
	}
	victim := filepath.Join(outside, "victim.txt")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatalf("write victim: %v", err)
	}
	return linkFixture{root: root, outside: outside, victim: victim}
}

// scriptedGroups answers RootsForWorkspace from a map and fails for a workspace it does not know.
type scriptedGroups map[string][]string

func (s scriptedGroups) RootsForWorkspace(_ context.Context, id string) ([]string, error) {
	if roots, ok := s[id]; ok {
		return roots, nil
	}
	return nil, errors.New("unknown workspace " + id)
}

func writeMux(t *testing.T, base string, groups GroupRootsResolver) *http.ServeMux {
	t.Helper()
	t.Setenv("FILE_BASE_PATH", base)
	h := NewFileManagerWriteHandlers(nil)
	if groups != nil {
		h.WithGroupRoots(groups)
	}
	mux := http.NewServeMux()
	h.Register(mux)
	return mux
}

func postJSON(mux *http.ServeMux, route, body, workspace string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", route, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if workspace != "" {
		req.Header.Set("X-Ukar-Workspace", workspace)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d, want %d, body=%s", rec.Code, want, rec.Body.String())
	}
}

func wantFile(t *testing.T, path, content string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s must exist: %v", path, err)
	}
	if string(got) != content {
		t.Fatalf("%s = %q, want %q", path, got, content)
	}
}

func wantAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s must not exist, lstat err=%v", path, err)
	}
}

func TestFileManagerDelete_throughEscapingLink_refused(t *testing.T) {
	fx := newLinkFixture(t)
	mux := writeMux(t, fx.root, nil)

	wantStatus(t, postJSON(mux, "/tools/file.delete", `{"path":"link/victim.txt"}`, ""), http.StatusBadRequest)
	wantFile(t, fx.victim, "keep")
}

func TestFileManagerDelete_insideRoot_removesThenReportsMissing(t *testing.T) {
	fx := newLinkFixture(t)
	mux := writeMux(t, fx.root, nil)
	inside := filepath.Join(fx.root, "a.txt")
	if err := os.WriteFile(inside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	wantStatus(t, postJSON(mux, "/tools/file.delete", `{"path":"a.txt"}`, ""), http.StatusOK)
	wantAbsent(t, inside)
	wantStatus(t, postJSON(mux, "/tools/file.delete", `{"path":"a.txt"}`, ""), http.StatusNotFound)
}

func TestFileManagerMove_toEscapingLink_refused(t *testing.T) {
	fx := newLinkFixture(t)
	mux := writeMux(t, fx.root, nil)
	src := filepath.Join(fx.root, "src.txt")
	if err := os.WriteFile(src, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}

	wantStatus(t, postJSON(mux, "/tools/file.move", `{"from":"src.txt","to":"link/moved.txt"}`, ""), http.StatusBadRequest)
	wantFile(t, src, "mine")
	wantAbsent(t, filepath.Join(fx.outside, "moved.txt"))
}

func TestFileManagerMove_fromEscapingLink_refused(t *testing.T) {
	fx := newLinkFixture(t)
	mux := writeMux(t, fx.root, nil)

	wantStatus(t, postJSON(mux, "/tools/file.move", `{"from":"link/victim.txt","to":"stolen.txt"}`, ""), http.StatusBadRequest)
	wantFile(t, fx.victim, "keep")
	wantAbsent(t, filepath.Join(fx.root, "stolen.txt"))
}

func TestFileManagerMove_insideRoot_createsTheParent(t *testing.T) {
	fx := newLinkFixture(t)
	mux := writeMux(t, fx.root, nil)
	src := filepath.Join(fx.root, "src.txt")
	if err := os.WriteFile(src, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}

	wantStatus(t, postJSON(mux, "/tools/file.move", `{"from":"src.txt","to":"sub/dir/b.txt"}`, ""), http.StatusOK)
	wantFile(t, filepath.Join(fx.root, "sub", "dir", "b.txt"), "mine")
	wantAbsent(t, src)
}

func TestFileManagerMove_acrossGroupRoots_refused(t *testing.T) {
	rootA, rootB := t.TempDir(), t.TempDir()
	mux := writeMux(t, rootA, scriptedGroups{"W": {rootA, rootB}})
	src := filepath.Join(rootA, "a.txt")
	if err := os.WriteFile(src, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}

	body := `{"from":"` + src + `","to":"` + filepath.Join(rootB, "a.txt") + `"}`
	wantStatus(t, postJSON(mux, "/tools/file.move", body, "W"), http.StatusBadRequest)
	wantFile(t, src, "mine")
	wantAbsent(t, filepath.Join(rootB, "a.txt"))

	// Inside one group root the same call still works.
	body = `{"from":"` + src + `","to":"` + filepath.Join(rootA, "moved.txt") + `"}`
	wantStatus(t, postJSON(mux, "/tools/file.move", body, "W"), http.StatusOK)
	wantFile(t, filepath.Join(rootA, "moved.txt"), "mine")
}

func TestFileManagerCreate_throughEscapingLink_refused(t *testing.T) {
	fx := newLinkFixture(t)
	mux := writeMux(t, fx.root, nil)

	body := `{"path":"link/new.txt","type":"raw","sections":{"body":"pwned"}}`
	wantStatus(t, postJSON(mux, "/tools/file.create", body, ""), http.StatusForbidden)
	wantAbsent(t, filepath.Join(fx.outside, "new.txt"))
}

func TestFileManagerCreate_throughDanglingLink_refused(t *testing.T) {
	fx := newLinkFixture(t)
	target := filepath.Join(fx.outside, "missing.txt")
	if err := os.Symlink(target, filepath.Join(fx.root, "dangling.txt")); err != nil {
		t.Fatal(err)
	}
	mux := writeMux(t, fx.root, nil)

	body := `{"path":"dangling.txt","type":"raw","sections":{"body":"pwned"}}`
	wantStatus(t, postJSON(mux, "/tools/file.create", body, ""), http.StatusForbidden)
	wantAbsent(t, target)
}

func TestFileManagerWrite_unknownWorkspaceHeader_refusedNotBasePath(t *testing.T) {
	base, known := t.TempDir(), t.TempDir()
	mux := writeMux(t, base, scriptedGroups{"KNOWN": {known}})
	body := `{"path":"x.txt","type":"raw","sections":{"body":"hello"}}`

	wantStatus(t, postJSON(mux, "/tools/file.create", body, "UNKNOWN"), http.StatusForbidden)
	wantAbsent(t, filepath.Join(base, "x.txt"))

	if rec := postJSON(mux, "/tools/file.create", body, "KNOWN"); rec.Code >= 300 {
		t.Fatalf("known workspace: status = %d, body=%s", rec.Code, rec.Body.String())
	}
	wantFile(t, filepath.Join(known, "x.txt"), "hello")
	wantAbsent(t, filepath.Join(base, "x.txt"))

	// No header at all keeps writing under the base path.
	if rec := postJSON(mux, "/tools/file.create", body, ""); rec.Code >= 300 {
		t.Fatalf("no header: status = %d, body=%s", rec.Code, rec.Body.String())
	}
	wantFile(t, filepath.Join(base, "x.txt"), "hello")
}

func TestFileManagerRead_safeFMFor_escapingLink_refused(t *testing.T) {
	fx := newLinkFixture(t)
	t.Setenv("FILE_BASE_PATH", fx.root)
	h := NewFileManagerReadHandlers(nil)
	req := httptest.NewRequest("POST", "/tools/file.read", nil)

	if _, ok := h.safeFMFor(req, "link/victim.txt"); ok {
		t.Error("a read through a link that leaves the root must be refused")
	}
	if abs, ok := h.safeFMFor(req, "inside.txt"); !ok || abs != filepath.Join(fx.root, "inside.txt") {
		t.Errorf("an ordinary path must still resolve, got ok=%v abs=%q", ok, abs)
	}
}

func TestGradle_safeFilePath_escapingLink_refused(t *testing.T) {
	fx := newLinkFixture(t)
	h := NewGradleHandlers(fx.root)
	req := httptest.NewRequest("POST", "/tools/gradle.get", nil)

	if _, ok := h.safeFilePath(req, httptest.NewRecorder(), "link/build.gradle"); ok {
		t.Error("a gradle path through a link that leaves the root must be refused")
	}
	if fp, ok := h.safeFilePath(req, httptest.NewRecorder(), "app/build.gradle"); !ok || fp != filepath.Join(fx.root, "app", "build.gradle") {
		t.Errorf("an ordinary gradle path must still resolve, got ok=%v fp=%q", ok, fp)
	}
}
