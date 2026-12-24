package wshttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// deleteScriptedRepo is a minimal in-memory WorkspaceRepository whose
// DeleteChecked can be scripted to simulate dependents, for exercising
// handleDelete's block/force/confirm semantics (CD-WORKSPACE-DELETE T05).
type deleteScriptedRepo struct {
	byID       map[string]*workspace.Workspace
	dependents map[string]int // non-zero counts returned unless force=true
}

func newDeleteScriptedRepo() *deleteScriptedRepo {
	return &deleteScriptedRepo{byID: map[string]*workspace.Workspace{}}
}

func (r *deleteScriptedRepo) FindByID(_ context.Context, id string) (*workspace.Workspace, error) {
	w, ok := r.byID[id]
	if !ok {
		return nil, workspace.ErrNotFound
	}
	return w, nil
}
func (r *deleteScriptedRepo) FindByDirectory(context.Context, string) (*workspace.Workspace, error) {
	return nil, workspace.ErrNotFound
}
func (r *deleteScriptedRepo) FindByDirectoryPrefix(context.Context, string) (*workspace.Workspace, error) {
	return nil, workspace.ErrNotFound
}
func (r *deleteScriptedRepo) List(context.Context, string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (r *deleteScriptedRepo) Save(_ context.Context, w *workspace.Workspace) error {
	r.byID[w.ID.String()] = w
	return nil
}
func (r *deleteScriptedRepo) Delete(_ context.Context, id string) error {
	delete(r.byID, id)
	return nil
}
func (r *deleteScriptedRepo) DeleteChecked(_ context.Context, id string, force bool) (map[string]int, error) {
	if !force && len(r.dependents) > 0 {
		return r.dependents, nil
	}
	delete(r.byID, id)
	return nil, nil
}
func (r *deleteScriptedRepo) FindGroupMembers(context.Context, string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (r *deleteScriptedRepo) Search(context.Context, string) ([]*workspace.Workspace, error) {
	return nil, nil
}

func doDelete(t *testing.T, h *wshttp.WorkspaceHandlers, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/tools/workspace.delete", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.Register(mux)
	mux.ServeHTTP(rec, req)
	return rec
}

// TestHandleDelete_ConfirmMissing_Returns400: confirm omitted (or false) is
// rejected before the service is even consulted — no accidental hard delete.
func TestHandleDelete_ConfirmMissing_Returns400(t *testing.T) {
	repo := newDeleteScriptedRepo()
	if err := repo.Save(context.Background(), &workspace.Workspace{
		ID: workspace.MustWorkspaceID("WS-DEL-A"), Name: "WS-DEL-A", Directory: t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	h := wshttp.NewWorkspaceHandlers(appworkspace.NewWorkspaceService(repo, nil), nil)

	rec := doDelete(t, h, map[string]any{"id": "WS-DEL-A"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if _, ok := repo.byID["WS-DEL-A"]; !ok {
		t.Error("workspace must NOT have been deleted when confirm is missing")
	}
}

// TestHandleDelete_NotFound_Returns404.
func TestHandleDelete_NotFound_Returns404(t *testing.T) {
	repo := newDeleteScriptedRepo()
	h := wshttp.NewWorkspaceHandlers(appworkspace.NewWorkspaceService(repo, nil), nil)

	rec := doDelete(t, h, map[string]any{"id": "WS-DEL-MISSING", "confirm": true})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
}

// TestHandleDelete_WithDependents_Blocked409: a workspace with dependents is
// blocked by default, returning the per-category counts, and is NOT deleted.
func TestHandleDelete_WithDependents_Blocked409(t *testing.T) {
	repo := newDeleteScriptedRepo()
	if err := repo.Save(context.Background(), &workspace.Workspace{
		ID: workspace.MustWorkspaceID("WS-DEL-B"), Name: "WS-DEL-B", Directory: t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	repo.dependents = map[string]int{"kb_epics": 1, "kb_cards": 3}
	h := wshttp.NewWorkspaceHandlers(appworkspace.NewWorkspaceService(repo, nil), nil)

	rec := doDelete(t, h, map[string]any{"id": "WS-DEL-B", "confirm": true})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Dependents map[string]int `json:"dependents"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Dependents["kb_epics"] != 1 || got.Dependents["kb_cards"] != 3 {
		t.Errorf("dependents = %v, want kb_epics=1 kb_cards=3", got.Dependents)
	}
	if _, ok := repo.byID["WS-DEL-B"]; !ok {
		t.Error("workspace must NOT have been deleted when blocked by dependents")
	}
}

// TestHandleDelete_ForceBypassesBlock: force=true deletes despite dependents.
func TestHandleDelete_ForceBypassesBlock(t *testing.T) {
	repo := newDeleteScriptedRepo()
	if err := repo.Save(context.Background(), &workspace.Workspace{
		ID: workspace.MustWorkspaceID("WS-DEL-C"), Name: "WS-DEL-C", Directory: t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	repo.dependents = map[string]int{"kb_epics": 1}
	h := wshttp.NewWorkspaceHandlers(appworkspace.NewWorkspaceService(repo, nil), nil)

	rec := doDelete(t, h, map[string]any{"id": "WS-DEL-C", "confirm": true, "force": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if _, ok := repo.byID["WS-DEL-C"]; ok {
		t.Error("workspace must have been deleted when force=true bypasses the block")
	}
}

// TestHandleDelete_NoDependents_HappyPathDeletes: zero dependents deletes the
// workspace outright, no force needed, using a throwaway test workspace only.
func TestHandleDelete_NoDependents_HappyPathDeletes(t *testing.T) {
	repo := newDeleteScriptedRepo()
	if err := repo.Save(context.Background(), &workspace.Workspace{
		ID: workspace.MustWorkspaceID("WS-DEL-D"), Name: "WS-DEL-D", Directory: t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	h := wshttp.NewWorkspaceHandlers(appworkspace.NewWorkspaceService(repo, nil), nil)

	rec := doDelete(t, h, map[string]any{"id": "WS-DEL-D", "confirm": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Deleted bool   `json:"deleted"`
		ID      string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !got.Deleted || got.ID != "WS-DEL-D" {
		t.Errorf("response = %+v, want deleted=true id=WS-DEL-D", got)
	}
	if _, ok := repo.byID["WS-DEL-D"]; ok {
		t.Error("workspace must have been actually removed from the repo")
	}
}
