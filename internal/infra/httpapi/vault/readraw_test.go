package vaulthttp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

)

// readraw_test.go — CD-WEB-024: vault.read-raw exposes VaultService.ReadRaw
// (previously only reachable internally by vault_compress/vault_dedup) so the
// SPA's scope-doc viewer can render a card's whole ScopeDoc file, not just one
// heading section (vault.read-section requires a non-empty headingPath and
// has no "whole document" mode). newTestVaultHandlers is shared from
// workspace_scope_test.go.

func doReadRaw(t *testing.T, mux *http.ServeMux, path string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(vaultReadRawReq{Path: path})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest("POST", "/tools/vault.read-raw", strings.NewReader(string(body)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestReadRaw_ReturnsWholeFileVerbatim(t *testing.T) {
	dir := t.TempDir()
	content := "---\ntitle: Example\n---\n## Heading\nbody text\n"
	if err := os.WriteFile(filepath.Join(dir, "doc.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	h := newTestVaultHandlers(t, dir)
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doReadRaw(t, mux, "doc.md")
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp vaultReadRawResp
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Content != content {
		t.Errorf("content mismatch — want verbatim file text:\nwant: %q\ngot:  %q", content, resp.Content)
	}
}

func TestReadRaw_MissingPath_Returns400(t *testing.T) {
	h := newTestVaultHandlers(t, t.TempDir())
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doReadRaw(t, mux, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestReadRaw_NonexistentFile_Returns404Or500(t *testing.T) {
	h := newTestVaultHandlers(t, t.TempDir())
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doReadRaw(t, mux, "nowhere.md")
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusInternalServerError {
		t.Fatalf("want 404 or 500 for a missing file, got %d: %s", rec.Code, rec.Body.String())
	}
}
