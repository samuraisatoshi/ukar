package wshttp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// TestHandleRegister_ValidVaultRel_Accepted: a plain relative vault_rel is
// accepted and echoed back.
func TestHandleRegister_ValidVaultRel_Accepted(t *testing.T) {
	directory := t.TempDir()
	svc := appworkspace.NewWorkspaceService(newGitRootFakeRepo(), nil)
	h := wshttp.NewWorkspaceHandlers(svc, nil)

	rec := doRegister(t, h, map[string]any{
		"id": "WS-VR-HTTP-A", "name": "WS-VR-HTTP-A", "directory": directory, "vaultRel": "obsidian_vault",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got workspace.Workspace
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.VaultRel != "obsidian_vault" {
		t.Errorf("VaultRel = %q, want %q", got.VaultRel, "obsidian_vault")
	}
}

// TestHandleRegister_AbsoluteVaultRel_Returns400: an absolute vault_rel is
// rejected with a clear 400.
func TestHandleRegister_AbsoluteVaultRel_Returns400(t *testing.T) {
	directory := t.TempDir()
	svc := appworkspace.NewWorkspaceService(newGitRootFakeRepo(), nil)
	h := wshttp.NewWorkspaceHandlers(svc, nil)

	rec := doRegister(t, h, map[string]any{
		"id": "WS-VR-HTTP-B", "name": "WS-VR-HTTP-B", "directory": directory, "vaultRel": "/etc/passwd",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
}

// TestHandleRegister_NoVaultRel_NoOp: omitting vault_rel still registers
// successfully and leaves VaultRel empty (legacy default preserved).
func TestHandleRegister_NoVaultRel_NoOp(t *testing.T) {
	directory := t.TempDir()
	svc := appworkspace.NewWorkspaceService(newGitRootFakeRepo(), nil)
	h := wshttp.NewWorkspaceHandlers(svc, nil)

	rec := doRegister(t, h, map[string]any{
		"id": "WS-VR-HTTP-C", "name": "WS-VR-HTTP-C", "directory": directory,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got workspace.Workspace
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.VaultRel != "" {
		t.Errorf("VaultRel = %q, want empty when omitted", got.VaultRel)
	}
}

// TestHandleUpdate_ValidVaultRel_Accepted: workspace.update accepts vault_rel
// on an existing workspace.
func TestHandleUpdate_ValidVaultRel_Accepted(t *testing.T) {
	directory := t.TempDir()
	repo := newGitRootFakeRepo()
	if err := repo.Save(context.Background(), &workspace.Workspace{
		ID: workspace.MustWorkspaceID("WS-VR-HTTP-D"), Name: "WS-VR-HTTP-D", Directory: directory,
	}); err != nil {
		t.Fatal(err)
	}
	h := wshttp.NewWorkspaceHandlers(appworkspace.NewWorkspaceService(repo, nil), nil)
	rec := doUpdate(t, h, map[string]any{"id": "WS-VR-HTTP-D", "vaultRel": "obsidian_vault"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if got := repo.byID["WS-VR-HTTP-D"].VaultRel; got != "obsidian_vault" {
		t.Errorf("VaultRel = %q, want %q", got, "obsidian_vault")
	}
}
