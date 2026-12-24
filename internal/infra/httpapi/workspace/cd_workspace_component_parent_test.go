package wshttp

// cd_workspace_component_parent_test.go — CD-WORKSPACE-COMPONENT-PARENT-FIELD:
// end-to-end HTTP repro of the exact bug Walaa reported. Before this fix,
// workspace.register with workspaceType:"component" always 400'd — there was
// no field anywhere to supply a parent_workspace_id.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

type cwcpFakeRepo struct {
	byID map[string]*workspace.Workspace
}

func newCWCPRepo() *cwcpFakeRepo { return &cwcpFakeRepo{byID: map[string]*workspace.Workspace{}} }

func (r *cwcpFakeRepo) FindByID(_ context.Context, id string) (*workspace.Workspace, error) {
	w, ok := r.byID[id]
	if !ok {
		return nil, workspace.ErrNotFound
	}
	return w, nil
}
func (r *cwcpFakeRepo) FindByDirectory(context.Context, string) (*workspace.Workspace, error) {
	return nil, workspace.ErrNotFound
}
func (r *cwcpFakeRepo) List(context.Context, string) ([]*workspace.Workspace, error) { return nil, nil }
func (r *cwcpFakeRepo) Save(_ context.Context, w *workspace.Workspace) error {
	r.byID[w.ID.String()] = w
	return nil
}
func (r *cwcpFakeRepo) Delete(_ context.Context, id string) error { delete(r.byID, id); return nil }
func (r *cwcpFakeRepo) DeleteChecked(context.Context, string, bool) (map[string]int, error) {
	return nil, nil
}
func (r *cwcpFakeRepo) FindByDirectoryPrefix(context.Context, string) (*workspace.Workspace, error) {
	return nil, nil
}
func (r *cwcpFakeRepo) FindGroupMembers(context.Context, string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (r *cwcpFakeRepo) Search(context.Context, string) ([]*workspace.Workspace, error) {
	return nil, nil
}

func newCWCPMux(repo *cwcpFakeRepo) *http.ServeMux {
	svc := appworkspace.NewWorkspaceService(repo, nil)
	h := NewWorkspaceHandlers(svc, nil)
	mux := http.NewServeMux()
	h.Register(mux)
	return mux
}

func TestHandleRegister_ComponentWithoutParent_Returns400(t *testing.T) {
	mux := newCWCPMux(newCWCPRepo())
	body := `{"id":"comp","name":"comp","directory":"/repo/comp","workspaceType":"component"}`
	req := httptest.NewRequest(http.MethodPost, "/tools/workspace.register", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body: %s)", rr.Code, rr.Body.String())
	}
}

func TestHandleRegister_ComponentWithParentWorkspaceId_Returns200AndPersists(t *testing.T) {
	repo := newCWCPRepo()
	mux := newCWCPMux(repo)

	registerOrch := `{"id":"orch","name":"orch","directory":"/repo/orch","workspaceType":"orchestrator"}`
	req := httptest.NewRequest(http.MethodPost, "/tools/workspace.register", strings.NewReader(registerOrch))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("register orch: status = %d, want 200 (body: %s)", rr.Code, rr.Body.String())
	}

	registerComp := `{"id":"comp","name":"comp","directory":"/repo/comp","workspaceType":"component","parentWorkspaceId":"orch"}`
	req = httptest.NewRequest(http.MethodPost, "/tools/workspace.register", strings.NewReader(registerComp))
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("register comp: status = %d, want 200 (body: %s)", rr.Code, rr.Body.String())
	}

	reloaded, err := repo.FindByID(context.Background(), "comp")
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if reloaded.ParentWorkspaceID != "orch" {
		t.Errorf("ParentWorkspaceID = %q, want %q", reloaded.ParentWorkspaceID, "orch")
	}
	if reloaded.WorkspaceType != workspace.TypeComponent {
		t.Errorf("WorkspaceType = %q, want %q", reloaded.WorkspaceType, workspace.TypeComponent)
	}
}
