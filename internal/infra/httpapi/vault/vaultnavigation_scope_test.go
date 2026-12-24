package vaulthttp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	vaultapp "github.com/samuraisatoshi/ukar/internal/app/vault"
	"github.com/samuraisatoshi/ukar/internal/domain/vault"
	vaultinfra "github.com/samuraisatoshi/ukar/internal/infra/vault"
)

func newTestNavHandlers(t *testing.T, defaultVaultDir string) *VaultNavigationHandlers {
	t.Helper()
	repo, err := vaultinfra.NewFilesystemVaultRepository(defaultVaultDir)
	if err != nil {
		t.Fatalf("NewFilesystemVaultRepository: %v", err)
	}
	return NewVaultNavigationHandlers(vaultapp.NewVaultService(repo))
}

func doInspect(t *testing.T, mux *http.ServeMux, wsID string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", "/tools/vault.inspect", nil)
	if wsID != "" {
		req.Header.Set("X-Ukar-Workspace", wsID)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// TestVaultInspect_NoHeader_LegacyBootBoundFallback: no X-Ukar-Workspace →
// still resolves the boot-bound default vault (legacy single-workspace
// behavior preserved, no resolver call attempted).
func TestVaultInspect_NoHeader_LegacyBootBoundFallback(t *testing.T) {
	defaultDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(defaultDir, "obsidian-vault"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	h := newTestNavHandlers(t, defaultDir).
		WithWorkspaceRoots(fakeWorkspaceRoot{"OTHER": t.TempDir()})
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doInspect(t, mux, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("no header: want 200 (boot-bound fallback), got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestVaultInspect_UnresolvableWorkspace_FailsLoud: header present but the
// workspace doesn't resolve — before CD-VAULT-WORKSPACE-SCOPE-HARDENING,
// vault.inspect had NO resolver at all and always silently returned the UKAR's
// own vault; now it must error instead.
func TestVaultInspect_UnresolvableWorkspace_FailsLoud(t *testing.T) {
	defaultDir := t.TempDir()
	h := newTestNavHandlers(t, defaultDir).
		WithWorkspaceRoots(fakeWorkspaceRoot{"OTHER": t.TempDir()})
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doInspect(t, mux, "NOT-REGISTERED")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("unresolvable workspace: want 500 (fail loud, never the UKAR's own vault), got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestVaultInspect_VaultRelHonored: a resolvable workspace with a custom
// VaultRel is inspected at that path, not the hardcoded "obsidian-vault".
func TestVaultInspect_VaultRelHonored(t *testing.T) {
	defaultDir := t.TempDir()
	otherRoot := t.TempDir()
	customVault := filepath.Join(otherRoot, "obsidian_vault")
	if err := os.MkdirAll(customVault, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(customVault, "note.md"), []byte("# Note\nbody"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	h := newTestNavHandlers(t, defaultDir).
		WithWorkspaceRoots(fakeVaultRootWithRel{root: otherRoot, vaultRel: "obsidian_vault", ok: true})
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doInspect(t, mux, "UKAR-CLI-V3")
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var result vault.VaultInspectResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if result.TotalDocs != 1 {
		t.Errorf("TotalDocs = %d, want 1 (from the custom VaultRel path, not the empty default vault)", result.TotalDocs)
	}
}
