package icghttp

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// CD-FSGRP-CONFINE-SYMLINK-ESCAPE: the export is written through os.Root, so a link named like the export
// file is not followed, and a workspace without an absolute directory is refused instead of written to the
// process working directory.

func exportInto(t *testing.T, directory string) *httptest.ResponseRecorder {
	t.Helper()
	src := &fakeGraphExportSource{
		graphs: map[string]icg.Graph{"prod": testGraph()},
		envWS:  map[string]string{"prod": "W1"},
	}
	repo := &fakeWorkspaceRepo{byID: map[string]*wsdomain.Workspace{
		"W1": {ID: wsdomain.MustWorkspaceID("W1"), Directory: directory},
	}}
	mux := http.NewServeMux()
	NewICGGraphExportHandlers(src, repo, "W1").Register(mux)
	req := httptest.NewRequest("POST", "/tools/icg.graph-view-export", strings.NewReader(`{"env":"prod","workspace_id":"W1"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestGraphViewExport_LinkNamedLikeTheExport_NotFollowed(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	target := filepath.Join(outside, "stolen.html")
	if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, icgGraphFileName)); err != nil {
		t.Skipf("symbolic links are not available here: %v", err)
	}

	rec := exportInto(t, dir)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (write refused), body=%s", rec.Code, rec.Body.String())
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "keep" {
		t.Fatalf("the object outside the directory must be untouched, got %q err=%v", got, err)
	}
}

func TestGraphViewExport_EmptyOrRelativeDirectory_Refused(t *testing.T) {
	for _, dir := range []string{"", "relative/dir"} {
		rec := exportInto(t, dir)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("directory %q: status = %d, want 400, body=%s", dir, rec.Code, rec.Body.String())
		}
	}
	if _, err := os.Lstat(filepath.Join("relative", "dir", icgGraphFileName)); err == nil {
		t.Error("a relative directory must not be written under the working directory")
	}
}
