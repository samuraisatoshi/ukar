package vaulthttp

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/fsconfine"
)

// CD-FILES-SCRATCH-ROOTS: the file read and write tools reach a scratch root with no registration.
// Design: vault 11-Domain-Reference/CD-FILES-SCRATCH-ROOTS-spec.md.

const scratchWS = "WS"

// scratchFixture is a workspace folder and a scratch folder. groups is the answer of the resolver.
type scratchFixture struct {
	ws, scratch string
	with, plain scriptedGroups
}

func newScratchFixture(t *testing.T) scratchFixture {
	t.Helper()
	ws, scratch := t.TempDir(), t.TempDir()
	roots, err := fsconfine.ScratchRoots(scratch, "")
	if err != nil {
		t.Fatal(err)
	}
	return scratchFixture{
		ws: ws, scratch: scratch,
		with:  scriptedGroups{scratchWS: append([]string{ws}, roots...)},
		plain: scriptedGroups{scratchWS: {ws}},
	}
}

func readMux(t *testing.T, base string, groups GroupRootsResolver) *http.ServeMux {
	t.Helper()
	t.Setenv("FILE_BASE_PATH", base)
	h := NewFileManagerReadHandlers(nil).WithGroupRoots(groups)
	mux := http.NewServeMux()
	h.Register(mux)
	return mux
}

func TestScratchRoots_writeReadEditInTheScratchFolder(t *testing.T) {
	fx := newScratchFixture(t)
	w, r := writeMux(t, fx.ws, fx.with), readMux(t, fx.ws, fx.with)
	file := filepath.Join(fx.scratch, "scratchpad", "ux24", "notes.txt")

	wantStatus(t, postJSON(w, "/tools/file.create", `{"path":`+quote(file)+`,"type":"raw","sections":{"body":"hello"}}`, scratchWS), http.StatusCreated)
	rec := postJSON(r, "/tools/file.read", `{"path":`+quote(file)+`}`, scratchWS)
	wantStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), "hello") {
		t.Fatalf("the read must return the file text, got %s", rec.Body.String())
	}
	wantStatus(t, postJSON(w, "/tools/file.edit-lines", `{"path":`+quote(file)+`,"start_line":1,"end_line":1,"new_content":"bye"}`, scratchWS), http.StatusOK)
	got, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(got), "bye") || strings.Contains(string(got), "hello") {
		t.Fatalf("the edit must change the file on disk, got %q, err %v", got, err)
	}
}

func TestScratchRoots_withoutTheRootsTheScratchFolderIsRefused(t *testing.T) {
	fx := newScratchFixture(t)
	file := filepath.Join(fx.scratch, "notes.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, postJSON(readMux(t, fx.ws, fx.plain), "/tools/file.read", `{"path":`+quote(file)+`}`, scratchWS), http.StatusBadRequest)
	wantStatus(t, postJSON(writeMux(t, fx.ws, fx.plain), "/tools/file.create", `{"path":`+quote(filepath.Join(fx.scratch, "new.txt"))+`,"type":"raw","sections":{"body":"x"}}`, scratchWS), http.StatusForbidden)
	wantAbsent(t, filepath.Join(fx.scratch, "new.txt"))
}

func TestScratchRoots_aRelativePathStaysInTheWorkspace(t *testing.T) {
	fx := newScratchFixture(t)
	if err := os.WriteFile(filepath.Join(fx.ws, "rel.txt"), []byte("from-workspace"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fx.scratch, "rel.txt"), []byte("from-scratch"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := postJSON(readMux(t, fx.ws, fx.with), "/tools/file.read", `{"path":"rel.txt"}`, scratchWS)
	wantStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), "from-workspace") || strings.Contains(rec.Body.String(), "from-scratch") {
		t.Fatalf("a relative path must anchor to the workspace folder, got %s", rec.Body.String())
	}
}

func TestScratchRoots_aLinkOutOfTheScratchFolderIsRefused(t *testing.T) {
	fx := newScratchFixture(t)
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.txt")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(fx.scratch, "escape")); err != nil {
		t.Skipf("symbolic links are not available here: %v", err)
	}
	path := filepath.Join(fx.scratch, "escape", "victim.txt")
	wantStatus(t, postJSON(readMux(t, fx.ws, fx.with), "/tools/file.read", `{"path":`+quote(path)+`}`, scratchWS), http.StatusBadRequest)
	wantStatus(t, postJSON(writeMux(t, fx.ws, fx.with), "/tools/file.delete", `{"path":`+quote(path)+`}`, scratchWS), http.StatusBadRequest)
	wantFile(t, victim, "keep")
}

func TestScratchRoots_aSensitiveFileInTheScratchFolderStaysBlocked(t *testing.T) {
	fx := newScratchFixture(t)
	envFile := filepath.Join(fx.scratch, ".env")
	if err := os.WriteFile(envFile, []byte("TOKEN=do-not-leak"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := postJSON(readMux(t, fx.ws, fx.with), "/tools/file.read", `{"path":`+quote(envFile)+`}`, scratchWS)
	wantStatus(t, rec, http.StatusForbidden)
	if strings.Contains(rec.Body.String(), "do-not-leak") {
		t.Fatalf("the answer must not hold the secret, got %s", rec.Body.String())
	}
}

// quote returns s as a JSON string.
func quote(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}
