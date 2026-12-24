package raghttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
)

type fakeGraphBuilder struct {
	data dmapp.GraphData
	err  error
}

func (f *fakeGraphBuilder) BuildGraph(_ context.Context, _ string, _ dmapp.GraphExportOptions) (dmapp.GraphData, error) {
	return f.data, f.err
}

type fakeDocAnnotator struct{}

func (f *fakeDocAnnotator) Annotate(_ context.Context, _ string, nodes []dmapp.GraphNode, _ dmapp.DocCorrelationOptions) ([]dmapp.GraphNode, error) {
	return nodes, nil
}

type fakeGitAnnotator struct{}

func (f *fakeGitAnnotator) Annotate(_ context.Context, _ string, nodes []dmapp.GraphNode, _ dmapp.GitHistoryOptions) []dmapp.GraphNode {
	return nodes
}

func viewExportRequest(t *testing.T, body map[string]any) *http.Request {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	return httptest.NewRequest(http.MethodPost, "/tools/domainmap.view-export", bytes.NewReader(b))
}

func TestHandleViewExport_HappyPath(t *testing.T) {
	tmp := t.TempDir()
	data := dmapp.GraphData{
		Nodes: []dmapp.GraphNode{{ID: "pkg/a", Pkg: "pkg/a", Label: "a", Count: 3, Group: "pkg"}},
		Edges: []dmapp.GraphEdge{},
	}
	h := NewTestViewExportHandlers(
		&fakeGraphBuilder{data: data},
		&fakeDocAnnotator{},
		&fakeGitAnnotator{},
		nil,
		&fakeWsRepo{dir: tmp},
		tmp,
	)

	req := viewExportRequest(t, map[string]any{"workspace_id": "ws-test"})
	rw := httptest.NewRecorder()
	h.handleViewExport(rw, req)

	if rw.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rw.Code, rw.Body.String())
	}
	var resp viewExportResp
	if err := json.Unmarshal(rw.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.NodeCount != 1 {
		t.Errorf("want node_count=1, got %d", resp.NodeCount)
	}
	if filepath.Base(resp.Path) != "domainmap-graph.html" {
		t.Errorf("unexpected path: %s", resp.Path)
	}
	written, err := os.ReadFile(resp.Path)
	if err != nil {
		t.Fatalf("read written html: %v", err)
	}
	if !bytes.Contains(written, []byte(`"pkg/a"`)) {
		t.Errorf("written HTML does not contain injected graph data")
	}
	if bytes.Contains(written, []byte("__GRAPH_DATA__")) {
		t.Errorf("placeholder __GRAPH_DATA__ was not replaced")
	}
}

func TestHandleViewExport_OutOfBaseRootRejected(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir() // sibling dir, NOT inside base
	h := NewTestViewExportHandlers(
		&fakeGraphBuilder{data: dmapp.GraphData{}},
		&fakeDocAnnotator{},
		&fakeGitAnnotator{},
		nil,
		&fakeWsRepo{dir: ""}, // no workspace resolvable — root must stand on its own
		base,
	)

	req := viewExportRequest(t, map[string]any{"workspace_id": "ws-test", "root": outside})
	rw := httptest.NewRecorder()
	h.handleViewExport(rw, req)

	if rw.Code != http.StatusBadRequest {
		t.Fatalf("want 400 for out-of-base root, got %d: %s", rw.Code, rw.Body.String())
	}
}

func TestHandleViewExport_MissingWorkspaceID(t *testing.T) {
	h := NewTestViewExportHandlers(&fakeGraphBuilder{}, &fakeDocAnnotator{}, &fakeGitAnnotator{}, nil, &fakeWsRepo{}, "")

	req := viewExportRequest(t, map[string]any{})
	rw := httptest.NewRecorder()
	h.handleViewExport(rw, req)

	if rw.Code != http.StatusBadRequest {
		t.Fatalf("want 400 for missing workspace_id, got %d", rw.Code)
	}
}

func TestHandleViewExport_EscapesScriptCloseInGraphData(t *testing.T) {
	tmp := t.TempDir()
	data := dmapp.GraphData{
		Nodes: []dmapp.GraphNode{{
			ID: "pkg/a", Pkg: "pkg/a", Label: "a", Count: 1, Group: "pkg",
			Docs: []dmapp.NodeDoc{{ID: "CD-1", Type: "card", Title: "t", HTML: "<p>bye</script><script>alert(1)</script></p>"}},
		}},
	}
	h := NewTestViewExportHandlers(&fakeGraphBuilder{data: data}, &fakeDocAnnotator{}, &fakeGitAnnotator{}, nil, &fakeWsRepo{dir: tmp}, tmp)

	req := viewExportRequest(t, map[string]any{"workspace_id": "ws-test"})
	rw := httptest.NewRecorder()
	h.handleViewExport(rw, req)

	var resp viewExportResp
	if err := json.Unmarshal(rw.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	written, err := os.ReadFile(resp.Path)
	if err != nil {
		t.Fatalf("read written html: %v", err)
	}
	if bytes.Contains(written, []byte("</script><script>alert(1)")) {
		t.Errorf("raw </script> sequence from doc HTML must be escaped before embedding in the page's <script> block")
	}
}

// TestTopologyToGraphData_AggregatesEdgesByWeight: CD-DOMAINMAP-GROUP-EDGE-
// WEIGHT. Real case (acme-api): BACK-END has N distinct registered contracts
// each with CLIENT-PORTAL as a validated dependent — WorkspaceTopology
// carries N WorkspaceEdge (same source/target/kind, different Label), which
// must collapse into a single GraphEdge with Weight=N, not N edges each with
// Weight=1 (the panel rendered N identical-looking rows before this fix).
func TestTopologyToGraphData_AggregatesEdgesByWeight(t *testing.T) {
	topo := dmapp.WorkspaceTopology{
		Workspaces: []dmapp.WorkspaceNode{{ID: "BACK-END"}, {ID: "CLIENT-PORTAL"}},
		Edges: []dmapp.WorkspaceEdge{
			{Source: "BACK-END", Target: "CLIENT-PORTAL", Kind: dmapp.WorkspaceEdgeContract, Label: "contracts/a.md"},
			{Source: "BACK-END", Target: "CLIENT-PORTAL", Kind: dmapp.WorkspaceEdgeContract, Label: "contracts/b.md"},
			{Source: "BACK-END", Target: "CLIENT-PORTAL", Kind: dmapp.WorkspaceEdgeContract, Label: "contracts/c.md"},
		},
	}
	data := topologyToGraphData(topo)
	if len(data.Edges) != 1 {
		t.Fatalf("want 1 aggregated edge, got %d: %+v", len(data.Edges), data.Edges)
	}
	e := data.Edges[0]
	if e.Source != "BACK-END" || e.Target != "CLIENT-PORTAL" || e.Kind != dmapp.WorkspaceEdgeContract {
		t.Errorf("unexpected aggregated edge identity: %+v", e)
	}
	if e.Weight != 3 {
		t.Errorf("want Weight=3 (one per distinct contract), got %d", e.Weight)
	}
}

// TestTopologyToGraphData_DifferentKindsNeverCollapse: two edges between the
// same (source,target) pair but different Kind (e.g. a real contract AND a
// deploy-manifest-consumer heuristic) must remain distinct GraphEdge — Kind
// is part of the identity, aggregation must not conflate different edge
// semantics into one count.
func TestTopologyToGraphData_DifferentKindsNeverCollapse(t *testing.T) {
	topo := dmapp.WorkspaceTopology{
		Workspaces: []dmapp.WorkspaceNode{{ID: "BACK-END"}, {ID: "CLIENT-PORTAL"}},
		Edges: []dmapp.WorkspaceEdge{
			{Source: "BACK-END", Target: "CLIENT-PORTAL", Kind: dmapp.WorkspaceEdgeContract, Label: "contracts/a.md"},
			{Source: "BACK-END", Target: "CLIENT-PORTAL", Kind: dmapp.WorkspaceEdgeDeployConsumer, Label: "core-api"},
		},
	}
	data := topologyToGraphData(topo)
	if len(data.Edges) != 2 {
		t.Fatalf("want 2 distinct edges (different Kind), got %d: %+v", len(data.Edges), data.Edges)
	}
	for _, e := range data.Edges {
		if e.Weight != 1 {
			t.Errorf("each distinct-kind edge should have Weight=1 (no cross-kind collapsing), got %+v", e)
		}
	}
}
