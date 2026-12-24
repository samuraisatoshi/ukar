package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// ── stub repos ───────────────────────────────────────────────────────────────

type stubWsRepo29 struct{}

// knownID is the only ID the stub knows about; rename checks target absence.
const knownID29 = "test-ws"

func (s *stubWsRepo29) FindByID(_ context.Context, id string) (*workspace.Workspace, error) {
	if id != knownID29 {
		return nil, nil
	}
	ws := &workspace.Workspace{}
	ws.ID = workspace.MustWorkspaceID(id)
	ws.Name = "test"
	ws.Status = workspace.StatusActive
	ws.CloudProjects = []workspace.CloudProjectEntry{{ID: "proj", Env: "dev"}}
	return ws, nil
}
func (s *stubWsRepo29) FindByDirectory(_ context.Context, _ string) (*workspace.Workspace, error) {
	return nil, nil
}
func (s *stubWsRepo29) List(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return []*workspace.Workspace{}, nil
}
func (s *stubWsRepo29) Save(_ context.Context, _ *workspace.Workspace) error { return nil }
func (s *stubWsRepo29) Delete(_ context.Context, _ string) error             { return nil }
func (s *stubWsRepo29) DeleteChecked(_ context.Context, _ string, _ bool) (map[string]int, error) {
	return nil, nil
}
func (s *stubWsRepo29) FindGroupMembers(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (s *stubWsRepo29) FindByDirectoryPrefix(_ context.Context, _ string) (*workspace.Workspace, error) {
	return nil, nil
}
func (s *stubWsRepo29) Search(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return nil, nil
}

// Rename implements the optional atomic-rename interface checked by WorkspaceService.
func (s *stubWsRepo29) Rename(_ context.Context, _, _ string) error { return nil }

type stubWsDepRepo29 struct{}

func (s *stubWsDepRepo29) FindDeps(_ context.Context, _ string) ([]workspace.WorkspaceDep, error) {
	return nil, nil
}
func (s *stubWsDepRepo29) FindDependents(_ context.Context, _ string) ([]workspace.WorkspaceDep, error) {
	return nil, nil
}
func (s *stubWsDepRepo29) SaveDep(_ context.Context, _ workspace.WorkspaceDep) error { return nil }
func (s *stubWsDepRepo29) DeleteDep(_ context.Context, _, _ string) error            { return nil }

// ── helpers ──────────────────────────────────────────────────────────────────

func newWsHandlers29() *wshttp.WorkspaceHandlers {
	svc := appworkspace.NewWorkspaceService(&stubWsRepo29{}, &stubWsDepRepo29{})
	return wshttp.NewWorkspaceHandlers(svc, nil)

}

func smokeWs(t *testing.T, mux *http.ServeMux, method, path, body string) {
	t.Helper()
	var reqBody *strings.Reader
	if body != "" {
		reqBody = strings.NewReader(body)
	} else {
		reqBody = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, reqBody)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code == http.StatusNotFound || rr.Code == http.StatusMethodNotAllowed {
		t.Errorf("%s %s: got %d (route not registered)", method, path, rr.Code)
	}
}

// ── test ─────────────────────────────────────────────────────────────────────

func TestEP029SmokeWorkspaceEndpoints(t *testing.T) {
	h := newWsHandlers29()
	mux := http.NewServeMux()
	h.Register(mux)

	smokeWs(t, mux, http.MethodGet, "/tools/workspace.list", "")
	smokeWs(t, mux, http.MethodPost, "/tools/workspace.info", `{"id":"test-ws"}`)
	smokeWs(t, mux, http.MethodPost, "/tools/workspace.register", `{"id":"test-ws","name":"Test","directory":"/tmp/test"}`)
	smokeWs(t, mux, http.MethodPost, "/tools/workspace.update", `{"id":"test-ws","name":"Updated"}`)
	smokeWs(t, mux, http.MethodPost, "/tools/workspace.link", `{"action":"add","sourceId":"ws-a","targetId":"ws-b","depType":"depends_on"}`)
	smokeWs(t, mux, http.MethodPost, "/tools/workspace.rename", `{"oldId":"test-ws","newId":"test-ws2"}`)
	smokeWs(t, mux, http.MethodPost, "/tools/workspace.get-context", `{"id":"test-ws"}`)
	smokeWs(t, mux, http.MethodPost, "/tools/workspace.set-context", `{"id":"test-ws","context":{}}`)
	smokeWs(t, mux, http.MethodPost, "/tools/workspace.set-env", `{"id":"test-ws","key":"FOO","value":"bar"}`)
	smokeWs(t, mux, http.MethodPost, "/tools/workspace.unset-env", `{"id":"test-ws","key":"FOO"}`)
	smokeWs(t, mux, http.MethodPost, "/tools/workspace.cloud-project-add", `{"workspaceId":"test-ws","projectId":"proj","env":"dev"}`)
	smokeWs(t, mux, http.MethodPost, "/tools/workspace.cloud-project-remove", `{"workspaceId":"test-ws","projectId":"proj","env":"dev"}`)
	smokeWs(t, mux, http.MethodPost, "/tools/workspace.set-active-env", `{"id":"test-ws","env":"dev"}`)
}
