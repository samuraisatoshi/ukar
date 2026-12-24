package raghttp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
)

type fakeTopologyBuilder struct {
	topo dmapp.WorkspaceTopology
	err  error
}

func (f *fakeTopologyBuilder) BuildTopology(_ context.Context, _ string) (dmapp.WorkspaceTopology, error) {
	return f.topo, f.err
}

func graphUIRequest(target string) *http.Request {
	return httptest.NewRequest(http.MethodGet, target, nil)
}

func TestHandleGraphUI_GroupMode_HappyPath(t *testing.T) {
	topo := dmapp.WorkspaceTopology{
		Workspaces: []dmapp.WorkspaceNode{
			{ID: "ORCH", Name: "Orchestrator", Type: "orchestrator"},
			{ID: "COMP-A", Name: "Component A", Type: "component", ParentID: "ORCH"},
		},
		Edges: []dmapp.WorkspaceEdge{
			{Source: "ORCH", Target: "COMP-A", Kind: dmapp.WorkspaceEdgeStructural},
		},
	}
	h := NewTestViewExportHandlers(&fakeGraphBuilder{}, &fakeDocAnnotator{}, &fakeGitAnnotator{}, &fakeTopologyBuilder{topo: topo}, &fakeWsRepo{}, "")

	rw := httptest.NewRecorder()
	h.handleGraphUI(rw, graphUIRequest("/ui/domainmap-graph?workspace_id=ORCH&group=1"))

	if rw.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rw.Code, rw.Body.String())
	}
	body := rw.Body.Bytes()
	if !bytes.Contains(body, []byte(`"ORCH"`)) || !bytes.Contains(body, []byte(`"COMP-A"`)) {
		t.Errorf("group-mode HTML must embed both workspace nodes, got body without them")
	}
	if !bytes.Contains(body, []byte("const GROUP_MODE = true;")) {
		t.Errorf("want GROUP_MODE=true injected, body: %s", excerptAround(body, "GROUP_MODE"))
	}
	if bytes.Contains(body, []byte("__GROUP_MODE__")) || bytes.Contains(body, []byte("__BASE_PATH__")) {
		t.Errorf("template placeholders were not fully replaced")
	}
}

func TestHandleGraphUI_PackageMode_HappyPath(t *testing.T) {
	data := dmapp.GraphData{
		Nodes: []dmapp.GraphNode{{ID: "pkg/a", Pkg: "pkg/a", Label: "a", Count: 2, Group: "pkg"}},
	}
	h := NewTestViewExportHandlers(&fakeGraphBuilder{data: data}, &fakeDocAnnotator{}, &fakeGitAnnotator{}, nil, &fakeWsRepo{dir: "/tmp"}, "")

	rw := httptest.NewRecorder()
	h.handleGraphUI(rw, graphUIRequest("/ui/domainmap-graph?workspace_id=ws-test"))

	if rw.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rw.Code, rw.Body.String())
	}
	body := rw.Body.Bytes()
	if !bytes.Contains(body, []byte(`"pkg/a"`)) {
		t.Errorf("package-mode HTML must embed the graph data")
	}
	if !bytes.Contains(body, []byte("const GROUP_MODE = false;")) {
		t.Errorf("want GROUP_MODE=false injected, body: %s", excerptAround(body, "GROUP_MODE"))
	}
}

func TestHandleGraphUI_StandaloneWorkspace_GroupModeSingleNode(t *testing.T) {
	topo := dmapp.WorkspaceTopology{
		Workspaces: []dmapp.WorkspaceNode{{ID: "SOLO", Name: "Standalone", Type: "standalone"}},
	}
	h := NewTestViewExportHandlers(&fakeGraphBuilder{}, &fakeDocAnnotator{}, &fakeGitAnnotator{}, &fakeTopologyBuilder{topo: topo}, &fakeWsRepo{}, "")

	rw := httptest.NewRecorder()
	h.handleGraphUI(rw, graphUIRequest("/ui/domainmap-graph?workspace_id=SOLO&group=1"))

	if rw.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rw.Code, rw.Body.String())
	}
	if !bytes.Contains(rw.Body.Bytes(), []byte(`"SOLO"`)) {
		t.Errorf("standalone group view must still render the single workspace node")
	}
}

func TestHandleGraphUI_MissingWorkspaceID(t *testing.T) {
	h := NewTestViewExportHandlers(&fakeGraphBuilder{}, &fakeDocAnnotator{}, &fakeGitAnnotator{}, nil, &fakeWsRepo{}, "")

	rw := httptest.NewRecorder()
	h.handleGraphUI(rw, graphUIRequest("/ui/domainmap-graph"))

	if rw.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rw.Code)
	}
}

func TestHandleGraphUI_GroupModeWithoutTopologyConfigured(t *testing.T) {
	h := NewTestViewExportHandlers(&fakeGraphBuilder{}, &fakeDocAnnotator{}, &fakeGitAnnotator{}, nil, &fakeWsRepo{}, "")

	rw := httptest.NewRecorder()
	h.handleGraphUI(rw, graphUIRequest("/ui/domainmap-graph?workspace_id=ws-test&group=1"))

	if rw.Code != http.StatusNotImplemented {
		t.Fatalf("want 501 when topology is not configured, got %d", rw.Code)
	}
}

func excerptAround(body []byte, marker string) string {
	i := bytes.Index(body, []byte(marker))
	if i < 0 {
		return "(marker not found)"
	}
	start, end := i-40, i+40
	if start < 0 {
		start = 0
	}
	if end > len(body) {
		end = len(body)
	}
	return string(body[start:end])
}
