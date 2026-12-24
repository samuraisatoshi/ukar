package vaulthttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// fakeVaultRootWithRel is a scripted VaultRootResolver that also carries a
// per-workspace VaultRel override (CD-VAULT-WORKSPACE-SCOPE-HARDENING).
type fakeVaultRootWithRel struct {
	root     string
	vaultRel string
	ok       bool
}

func (f fakeVaultRootWithRel) VaultRootForWorkspace(_ context.Context, _ string) (string, string, bool) {
	return f.root, f.vaultRel, f.ok
}

// TestVaultCreateDocument_VaultRelHonored: a workspace with a custom VaultRel
// (e.g. UKAR-CLI-V3's real "obsidian_vault", underscore) must be written under
// that path, not the hardcoded "obsidian-vault" default.
func TestVaultCreateDocument_VaultRelHonored(t *testing.T) {
	defaultDir := t.TempDir()
	otherRoot := t.TempDir()

	h := newTestVaultHandlers(t, defaultDir).
		WithWorkspaceRoots(fakeVaultRootWithRel{root: otherRoot, vaultRel: "obsidian_vault", ok: true})
	mux := http.NewServeMux()
	h.Register(mux)

	body, _ := json.Marshal(map[string]any{"path": "note.md", "body": "content"})
	req := httptest.NewRequest("POST", "/tools/vault.create-document", bytes.NewReader(body))
	req.Header.Set("X-Ukar-Workspace", "UKAR-CLI-V3")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 201 {
		t.Fatalf("create-document: want 201, got %d: %s", rec.Code, rec.Body.String())
	}

	custom := filepath.Join(otherRoot, "obsidian_vault", "note.md")
	if _, err := os.Stat(custom); err != nil {
		t.Errorf("expected doc at %s (custom VaultRel), got: %v", custom, err)
	}
	legacy := filepath.Join(otherRoot, "obsidian-vault", "note.md")
	if _, err := os.Stat(legacy); err == nil {
		t.Error("doc must NOT have been written under the hardcoded \"obsidian-vault\" default when VaultRel overrides it")
	}
}

// TestVaultCreateDocument_RepoConstructionFails_FailsLoud: a resolvable
// workspace whose vault path can't be opened as a repository must still
// error, never silently fall back to the boot-bound vault.
func TestVaultCreateDocument_RepoConstructionFails_FailsLoud(t *testing.T) {
	defaultDir := t.TempDir()
	// otherRoot is a FILE, not a directory — vaultinfra.NewFilesystemVaultRepository
	// must fail to construct a repo rooted at <otherRoot>/obsidian-vault under it.
	otherRoot := t.TempDir()
	blocker := filepath.Join(otherRoot, "obsidian-vault")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o644); err != nil {
		t.Fatalf("setup: %v", err)
	}

	h := newTestVaultHandlers(t, defaultDir).
		WithWorkspaceRoots(fakeWorkspaceRoot{"BROKEN": otherRoot})
	mux := http.NewServeMux()
	h.Register(mux)

	body, _ := json.Marshal(map[string]any{"path": "note.md", "body": "content"})
	req := httptest.NewRequest("POST", "/tools/vault.create-document", bytes.NewReader(body))
	req.Header.Set("X-Ukar-Workspace", "BROKEN")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("want 500 (fail loud on repo construction failure), got %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(defaultDir, "note.md")); err == nil {
		t.Error("doc must NOT have been written into the default/boot vault when the workspace's own repo fails to construct")
	}
}
