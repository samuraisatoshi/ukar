package icghttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// fakeGraphExportSource is a minimal icgGraphExportSource for tests.
type fakeGraphExportSource struct {
	graphs map[string]icg.Graph
	envWS  map[string]string
}

func (f *fakeGraphExportSource) GraphView(_ context.Context, _, _, env string) (icg.Graph, error) {
	g, ok := f.graphs[env]
	if !ok {
		return icg.Graph{}, os.ErrNotExist
	}
	return g, nil
}

func (f *fakeGraphExportSource) EnvWorkspace(_ context.Context, workspaceID, env string) (bool, error) {
	ws, ok := f.envWS[env]
	return ok && ws == workspaceID, nil
}

// fakeWorkspaceRepo is a minimal wsdomain.WorkspaceRepository for tests.
type fakeWorkspaceRepo struct {
	byID map[string]*wsdomain.Workspace
}

func (f *fakeWorkspaceRepo) FindByID(_ context.Context, id string) (*wsdomain.Workspace, error) {
	ws, ok := f.byID[id]
	if !ok {
		return nil, os.ErrNotExist
	}
	return ws, nil
}

func (f *fakeWorkspaceRepo) FindByDirectory(context.Context, string) (*wsdomain.Workspace, error) {
	return nil, os.ErrNotExist
}
func (f *fakeWorkspaceRepo) List(context.Context, string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}
func (f *fakeWorkspaceRepo) Save(context.Context, *wsdomain.Workspace) error { return nil }
func (f *fakeWorkspaceRepo) Delete(context.Context, string) error            { return nil }
func (f *fakeWorkspaceRepo) DeleteChecked(context.Context, string, bool) (map[string]int, error) {
	return nil, nil
}
func (f *fakeWorkspaceRepo) FindByDirectoryPrefix(context.Context, string) (*wsdomain.Workspace, error) {
	return nil, nil
}
func (f *fakeWorkspaceRepo) Search(context.Context, string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}
func (f *fakeWorkspaceRepo) FindGroupMembers(context.Context, string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}

func testGraph() icg.Graph {
	return icg.Graph{
		Env: "prod",
		Entities: []icg.Entity{
			{ID: "e1", TypeID: "service", Env: "prod", Name: "svc1", ComplianceStatus: icg.StatusCompliant},
			{ID: "e2", TypeID: "bucket", Env: "prod", Name: "bkt1", ComplianceStatus: icg.StatusWarning},
		},
		Edges: []icg.Edge{{ID: "ed1", FromID: "e1", ToID: "e2", RelationType: "uses"}},
	}
}

func TestHandleGraphViewExportWritesFile(t *testing.T) {
	dir := t.TempDir()
	src := &fakeGraphExportSource{
		graphs: map[string]icg.Graph{"prod": testGraph()},
		envWS:  map[string]string{"prod": "W1"},
	}
	repo := &fakeWorkspaceRepo{byID: map[string]*wsdomain.Workspace{
		"W1": {ID: wsdomain.MustWorkspaceID("W1"), Directory: dir},
	}}
	h := NewICGGraphExportHandlers(src, repo, "W1")
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest("POST", "/tools/icg.graph-view-export", strings.NewReader(`{"env":"prod","workspace_id":"W1"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	var resp graphViewExportResp
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.NodeCount != 2 || resp.EdgeCount != 1 {
		t.Errorf("resp = %+v, want NodeCount=2 EdgeCount=1", resp)
	}
	wantPath := filepath.Join(dir, "icg-graph.html")
	body, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("read exported file: %v", err)
	}
	if !strings.Contains(string(body), "svc1") {
		t.Error("exported HTML does not contain the entity name svc1")
	}
}

func TestHandleGraphViewExportUnmappedEnvFailsClearly(t *testing.T) {
	src := &fakeGraphExportSource{graphs: map[string]icg.Graph{"prod": testGraph()}, envWS: map[string]string{}}
	h := NewICGGraphExportHandlers(src, &fakeWorkspaceRepo{byID: map[string]*wsdomain.Workspace{}}, "W1")
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest("POST", "/tools/icg.graph-view-export", strings.NewReader(`{"env":"prod"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "env-workspace-link") {
		t.Errorf("body = %q, want it to mention icg.env-workspace-link", rec.Body.String())
	}
}

func TestHandleGraphUIServesLiveWithoutMapping(t *testing.T) {
	src := &fakeGraphExportSource{graphs: map[string]icg.Graph{"prod": testGraph()}, envWS: map[string]string{}}
	h := NewICGGraphExportHandlers(src, &fakeWorkspaceRepo{byID: map[string]*wsdomain.Workspace{}}, "W1")
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest("GET", "/ui/icg-graph?env=prod", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (live route needs no env-workspace mapping), body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", ct)
	}
	if !strings.Contains(rec.Body.String(), "svc1") {
		t.Error("live-served HTML does not contain the entity name svc1")
	}
}

func TestHandleGraphUIMissingEnv(t *testing.T) {
	h := NewICGGraphExportHandlers(&fakeGraphExportSource{}, &fakeWorkspaceRepo{}, "W1")
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest("GET", "/ui/icg-graph", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}
