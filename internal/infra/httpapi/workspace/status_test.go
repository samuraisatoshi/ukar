package wshttp_test

import (
	"context"
	"net/http"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// TestHandleUpdate_StatusArchived_Archives: status="archived" archives the
// workspace (CD-WORKSPACE-ARCHIVE-WIRING) — WorkspaceService.Archive already
// existed but was never reachable via HTTP/MCP before this fix.
func TestHandleUpdate_StatusArchived_Archives(t *testing.T) {
	repo := newGitRootFakeRepo()
	if err := repo.Save(context.Background(), &workspace.Workspace{
		ID: workspace.MustWorkspaceID("WS-ARCH-A"), Name: "WS-ARCH-A", Directory: t.TempDir(),
		Status: workspace.StatusActive,
	}); err != nil {
		t.Fatal(err)
	}
	h := wshttp.NewWorkspaceHandlers(appworkspace.NewWorkspaceService(repo, nil), nil)

	rec := doUpdate(t, h, map[string]any{"id": "WS-ARCH-A", "status": "archived"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if got := repo.byID["WS-ARCH-A"].Status; got != workspace.StatusArchived {
		t.Errorf("Status = %q, want %q", got, workspace.StatusArchived)
	}
}

// TestHandleUpdate_StatusActive_Reactivates: status="active" reactivates an
// archived workspace.
func TestHandleUpdate_StatusActive_Reactivates(t *testing.T) {
	repo := newGitRootFakeRepo()
	if err := repo.Save(context.Background(), &workspace.Workspace{
		ID: workspace.MustWorkspaceID("WS-ARCH-B"), Name: "WS-ARCH-B", Directory: t.TempDir(),
		Status: workspace.StatusArchived,
	}); err != nil {
		t.Fatal(err)
	}
	h := wshttp.NewWorkspaceHandlers(appworkspace.NewWorkspaceService(repo, nil), nil)

	rec := doUpdate(t, h, map[string]any{"id": "WS-ARCH-B", "status": "active"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if got := repo.byID["WS-ARCH-B"].Status; got != workspace.StatusActive {
		t.Errorf("Status = %q, want %q", got, workspace.StatusActive)
	}
}

// TestHandleUpdate_NoStatus_LegacyBehaviorPreserved: omitting status still
// updates other fields without touching Status at all.
func TestHandleUpdate_NoStatus_LegacyBehaviorPreserved(t *testing.T) {
	repo := newGitRootFakeRepo()
	if err := repo.Save(context.Background(), &workspace.Workspace{
		ID: workspace.MustWorkspaceID("WS-ARCH-C"), Name: "WS-ARCH-C", Directory: t.TempDir(),
		Status: workspace.StatusActive,
	}); err != nil {
		t.Fatal(err)
	}
	h := wshttp.NewWorkspaceHandlers(appworkspace.NewWorkspaceService(repo, nil), nil)

	rec := doUpdate(t, h, map[string]any{"id": "WS-ARCH-C", "description": "updated desc"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	got := repo.byID["WS-ARCH-C"]
	if got.Status != workspace.StatusActive {
		t.Errorf("Status = %q, want unchanged %q", got.Status, workspace.StatusActive)
	}
	if got.Description != "updated desc" {
		t.Errorf("Description = %q, want %q", got.Description, "updated desc")
	}
}

// TestHandleUpdate_InvalidStatus_Returns400: an unrecognized status value is
// rejected with a clear error, never silently dropped.
func TestHandleUpdate_InvalidStatus_Returns400(t *testing.T) {
	repo := newGitRootFakeRepo()
	if err := repo.Save(context.Background(), &workspace.Workspace{
		ID: workspace.MustWorkspaceID("WS-ARCH-D"), Name: "WS-ARCH-D", Directory: t.TempDir(),
		Status: workspace.StatusActive,
	}); err != nil {
		t.Fatal(err)
	}
	h := wshttp.NewWorkspaceHandlers(appworkspace.NewWorkspaceService(repo, nil), nil)

	rec := doUpdate(t, h, map[string]any{"id": "WS-ARCH-D", "status": "bogus"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if got := repo.byID["WS-ARCH-D"].Status; got != workspace.StatusActive {
		t.Errorf("Status must not change on invalid input; got %q", got)
	}
}
