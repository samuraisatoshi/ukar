package kbinfra_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	kbinfra "github.com/samuraisatoshi/ukar/internal/infra/kanban"
	vaultinfra "github.com/samuraisatoshi/ukar/internal/infra/vault"
)

type stubVaultResolver struct {
	entries map[string]struct {
		root string
		rel  string
		ok   bool
	}
}

func (s stubVaultResolver) VaultRootForWorkspace(_ context.Context, workspaceID string) (string, string, bool) {
	e, found := s.entries[workspaceID]
	if !found {
		return "", "", false
	}
	return e.root, e.rel, e.ok
}

func openVaultDocReader(dir string) (kbapp.DocTextReader, error) {
	repo, err := vaultinfra.NewFilesystemVaultRepository(dir)
	if err != nil {
		return nil, err
	}
	return kbinfra.NewVaultDocTextReader(repo), nil
}

func writeVaultDoc(t *testing.T, vaultRoot, rel, content string) {
	t.Helper()
	full := filepath.Join(vaultRoot, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestWorkspaceDocTextReader_ResolvesOwnVaultAndNeverBootFallback(t *testing.T) {
	bootVault := t.TempDir()
	wsARoot := t.TempDir()
	wsBRoot := t.TempDir()

	writeVaultDoc(t, bootVault, "12-Scope-Docs/X.md", "BOOT")
	writeVaultDoc(t, filepath.Join(wsARoot, "obsidian-vault"), "12-Scope-Docs/X.md", "WS-A")
	writeVaultDoc(t, filepath.Join(wsBRoot, "obsidian_vault"), "12-Scope-Docs/X.md", "WS-B")

	fallback, err := openVaultDocReader(bootVault)
	if err != nil {
		t.Fatalf("boot repo: %v", err)
	}
	resolver := stubVaultResolver{entries: map[string]struct {
		root string
		rel  string
		ok   bool
	}{
		"WS-A": {root: wsARoot, rel: "", ok: true},
		"WS-B": {root: wsBRoot, rel: "obsidian_vault", ok: true},
	}}

	textA, foundA, err := kbinfra.NewWorkspaceDocTextReader(resolver, openVaultDocReader, "WS-A", fallback).ReadDocText(context.Background(), "12-Scope-Docs/X.md")
	if err != nil || !foundA || textA != "WS-A" {
		t.Fatalf("WS-A got (%q, %v, %v), want (WS-A, true, nil)", textA, foundA, err)
	}

	textB, foundB, err := kbinfra.NewWorkspaceDocTextReader(resolver, openVaultDocReader, "WS-B", fallback).ReadDocText(context.Background(), "12-Scope-Docs/X.md")
	if err != nil || !foundB || textB != "WS-B" {
		t.Fatalf("WS-B got (%q, %v, %v), want (WS-B, true, nil)", textB, foundB, err)
	}

	textLegacy, foundLegacy, err := kbinfra.NewWorkspaceDocTextReader(resolver, openVaultDocReader, "", fallback).ReadDocText(context.Background(), "12-Scope-Docs/X.md")
	if err != nil || !foundLegacy || textLegacy != "BOOT" {
		t.Fatalf("empty ws got (%q, %v, %v), want (BOOT, true, nil)", textLegacy, foundLegacy, err)
	}
}

func TestWorkspaceDocTextReader_FailsClosedForUnknownAndUnsafeVaultRel(t *testing.T) {
	bootVault := t.TempDir()
	wsRoot := t.TempDir()
	writeVaultDoc(t, bootVault, "12-Scope-Docs/X.md", "BOOT")

	fallback, err := openVaultDocReader(bootVault)
	if err != nil {
		t.Fatalf("boot repo: %v", err)
	}
	resolver := stubVaultResolver{entries: map[string]struct {
		root string
		rel  string
		ok   bool
	}{
		"UNSAFE-DOTDOT": {root: wsRoot, rel: "../escape", ok: true},
		"UNSAFE-ABS":    {root: wsRoot, rel: "/etc", ok: true},
	}}

	for _, tc := range []string{"UNKNOWN-WS", "UNSAFE-DOTDOT", "UNSAFE-ABS"} {
		text, found, err := kbinfra.NewWorkspaceDocTextReader(resolver, openVaultDocReader, tc, fallback).ReadDocText(context.Background(), "12-Scope-Docs/X.md")
		if err == nil {
			t.Fatalf("%s: expected fail-closed error, got (%q, %v, nil)", tc, text, found)
		}
		if text != "" || found {
			t.Fatalf("%s: must not leak fallback content, got (%q, %v)", tc, text, found)
		}
		if !strings.Contains(err.Error(), tc) {
			t.Fatalf("%s: error should name workspace, got %q", tc, err.Error())
		}
	}
}
