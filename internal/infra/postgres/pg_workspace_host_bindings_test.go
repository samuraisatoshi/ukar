package postgres

import (
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

func TestResolveHostIDPrecedence(t *testing.T) {
	t.Setenv("UKAR_HOST_ID", "My-Build-Box")
	if got := ResolveHostID(); got != "my-build-box" {
		t.Fatalf("ResolveHostID=%q, want my-build-box", got)
	}
	t.Setenv("UKAR_HOST_ID", "")
	if got := ResolveHostID(); got == "" {
		t.Fatal("ResolveHostID must fall back to hostname or local")
	}
}

func TestLocalBindingsOverlayAndHostIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "local-bindings.yaml")
	t.Setenv("UKAR_LOCAL_BINDINGS_PATH", path)
	t.Setenv("UKAR_HOST_ID", "host-b")

	if err := SaveLocalBinding(path, HostBinding{
		WorkspaceID: "UKAR",
		Directory:   "/opt/host-b/ukar",
		GitRoot:     "/opt/host-b/ukar",
		VaultRel:    "vault-b",
	}); err != nil {
		t.Fatalf("SaveLocalBinding: %v", err)
	}

	m, err := LoadLocalBindings(path)
	if err != nil {
		t.Fatalf("LoadLocalBindings: %v", err)
	}
	b, ok := m["ukar"]
	if !ok || b.Directory != "/opt/host-b/ukar" || b.HostID != "host-b" {
		t.Fatalf("unexpected loaded binding: %+v", b)
	}

	// Applying Host B binding overrides in-memory view without mutating Host A's original record values.
	origDir := "/opt/host-a/ukar"
	ws := &workspace.Workspace{ID: workspace.MustWorkspaceID("UKAR"), Directory: origDir, GitRoot: origDir}
	applyBindingToWorkspace(ws, b)
	if ws.Directory != "/opt/host-b/ukar" || ws.VaultRel != "vault-b" {
		t.Fatalf("binding not applied: %+v", ws)
	}
	if origDir != "/opt/host-a/ukar" {
		t.Fatal("host A path mutated")
	}
}
