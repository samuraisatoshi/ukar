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

	vaultapp "github.com/samuraisatoshi/ukar/internal/app/vault"
	vaultinfra "github.com/samuraisatoshi/ukar/internal/infra/vault"
)

// fakeWorkspaceRoot is a scripted VaultRootResolver: known workspace ids
// resolve to a fixed root (with an optional VaultRel override), anything else
// is unknown.
type fakeWorkspaceRoot map[string]string

func (f fakeWorkspaceRoot) VaultRootForWorkspace(_ context.Context, workspaceID string) (string, string, bool) {
	root, ok := f[workspaceID]
	return root, "", ok
}

func newTestVaultHandlers(t *testing.T, defaultVaultDir string) *VaultHandlers {
	t.Helper()
	repo, err := vaultinfra.NewFilesystemVaultRepository(defaultVaultDir)
	if err != nil {
		t.Fatalf("NewFilesystemVaultRepository: %v", err)
	}
	return NewVaultHandlers(VaultDeps{Svc: vaultapp.NewVaultService(repo)})
}

// TestVaultCreateDocument_WorkspaceScope proves CD-VAULT-CREATE-DOC-WORKSPACE-SCOPE:
// a request carrying X-Ukar-Workspace for a registered workspace writes into that
// workspace's own <root>/obsidian-vault, not the boot-bound default vault; a
// request without the header (or for an unregistered workspace) still falls
// back to the default, unchanged.
func TestVaultCreateDocument_WorkspaceScope(t *testing.T) {
	defaultDir := t.TempDir()
	otherRoot := t.TempDir()

	h := newTestVaultHandlers(t, defaultDir).
		WithWorkspaceRoots(fakeWorkspaceRoot{"BACK-END": otherRoot})
	mux := http.NewServeMux()
	h.Register(mux)

	// 1. Scoped write: X-Ukar-Workspace=BACK-END must land under otherRoot/obsidian-vault.
	body, _ := json.Marshal(map[string]any{"path": "scope-docs/CD-2160.md", "body": "content"})
	req := httptest.NewRequest("POST", "/tools/vault.create-document", bytes.NewReader(body))
	req.Header.Set("X-Ukar-Workspace", "BACK-END")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 201 {
		t.Fatalf("scoped create-document: want 201, got %d: %s", rec.Code, rec.Body.String())
	}
	scopedPath := filepath.Join(otherRoot, "obsidian-vault", "scope-docs/CD-2160.md")
	if _, err := os.Stat(scopedPath); err != nil {
		t.Errorf("expected doc at %s (BACK-END's own vault), got: %v", scopedPath, err)
	}
	if _, err := os.Stat(filepath.Join(defaultDir, "scope-docs/CD-2160.md")); err == nil {
		t.Error("doc must NOT have been written into the default/boot vault — this is the exact bug being fixed")
	}

	// 2. No header → falls back to the default vault, unchanged.
	body2, _ := json.Marshal(map[string]any{"path": "scope-docs/CD-own.md", "body": "content"})
	req2 := httptest.NewRequest("POST", "/tools/vault.create-document", bytes.NewReader(body2))
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != 201 {
		t.Fatalf("unscoped create-document: want 201, got %d: %s", rec2.Code, rec2.Body.String())
	}
	if _, err := os.Stat(filepath.Join(defaultDir, "scope-docs/CD-own.md")); err != nil {
		t.Errorf("expected doc in default vault when no X-Ukar-Workspace header, got: %v", err)
	}

	// 3. Unregistered workspace id (header present but unresolvable) must fail
	// loud — CD-VAULT-WORKSPACE-SCOPE-HARDENING — and never write into the
	// boot-bound default vault. This is the exact incident being fixed: a
	// caller whose workspace didn't resolve had its write silently land in
	// the UKAR's own vault instead of erroring.
	body3, _ := json.Marshal(map[string]any{"path": "scope-docs/CD-unknown-ws.md", "body": "content"})
	req3 := httptest.NewRequest("POST", "/tools/vault.create-document", bytes.NewReader(body3))
	req3.Header.Set("X-Ukar-Workspace", "NOT-REGISTERED")
	rec3 := httptest.NewRecorder()
	mux.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusInternalServerError {
		t.Fatalf("unregistered-workspace create-document: want 500 (fail loud), got %d: %s", rec3.Code, rec3.Body.String())
	}
	if _, err := os.Stat(filepath.Join(defaultDir, "scope-docs/CD-unknown-ws.md")); err == nil {
		t.Error("doc must NOT have been written into the default/boot vault for an unresolved workspace")
	}
}

type fakeSingleWorkspaceRoot map[string]string

func (f fakeSingleWorkspaceRoot) RootForWorkspace(_ context.Context, workspaceID string) (string, bool) {
	root, ok := f[workspaceID]
	return root, ok
}

func TestFileManagerWriteHandlers_RefusesEmptyWorkspaceWhenResolverWired(t *testing.T) {
	baseDir := t.TempDir()
	wsDir := t.TempDir()
	target := filepath.Join(baseDir, "leak.md")
	if err := os.WriteFile(target, []byte("original\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FILE_BASE_PATH", baseDir)
	h := NewFileManagerWriteHandlers(fakeSingleWorkspaceRoot{"WS-A": wsDir})
	mux := http.NewServeMux()
	h.Register(mux)

	body, _ := json.Marshal(map[string]any{"path": "leak.md", "start_line": 1, "end_line": 1, "new_content": "leaked\n"})
	req := httptest.NewRequest(http.MethodPost, "/tools/file.edit-lines", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 refusal when X-Ukar-Workspace is empty and resolver is wired, got %d: %s", rec.Code, rec.Body.String())
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "original\n" {
		t.Fatalf("FILE_BASE_PATH file was modified: %q", string(got))
	}
}
