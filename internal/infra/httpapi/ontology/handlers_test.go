package ontology_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	apponto "github.com/samuraisatoshi/ukar/internal/app/ontology"
	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	ontohttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/ontology"
)

type stubRepo struct {
	nodes map[string]domain.OntologyNode
	edges map[string]domain.OntologyEdge
}

func newStubRepo() *stubRepo {
	return &stubRepo{nodes: map[string]domain.OntologyNode{}, edges: map[string]domain.OntologyEdge{}}
}

func (s *stubRepo) UpsertNode(_ context.Context, n domain.OntologyNode) error {
	s.nodes[n.WorkspaceID+"|"+n.ID] = n
	return nil
}
func (s *stubRepo) GetNode(_ context.Context, ws, id string) (domain.OntologyNode, error) {
	n, ok := s.nodes[ws+"|"+id]
	if !ok {
		return domain.OntologyNode{}, domain.ErrNotFound
	}
	return n, nil
}
func (s *stubRepo) ListNodes(_ context.Context, ws string, _ domain.NodeFilter) ([]domain.OntologyNode, error) {
	var out []domain.OntologyNode
	for _, n := range s.nodes {
		if n.WorkspaceID == ws {
			out = append(out, n)
		}
	}
	return out, nil
}
func (s *stubRepo) DeleteNode(_ context.Context, ws, id string) error {
	delete(s.nodes, ws+"|"+id)
	return nil
}
func (s *stubRepo) UpsertEdge(_ context.Context, e domain.OntologyEdge) error {
	s.edges[e.WorkspaceID+"|"+e.ID] = e
	return nil
}
func (s *stubRepo) GetEdge(_ context.Context, ws, id string) (domain.OntologyEdge, error) {
	e, ok := s.edges[ws+"|"+id]
	if !ok {
		return domain.OntologyEdge{}, domain.ErrNotFound
	}
	return e, nil
}
func (s *stubRepo) ListEdges(_ context.Context, ws string, _ domain.EdgeFilter) ([]domain.OntologyEdge, error) {
	var out []domain.OntologyEdge
	for _, e := range s.edges {
		if e.WorkspaceID == ws {
			out = append(out, e)
		}
	}
	return out, nil
}
func (s *stubRepo) UpdateEdgeStatus(_ context.Context, _ string, _ string, _ domain.LifecycleStatus, _ string) error {
	return nil
}
func (s *stubRepo) DeleteEdge(_ context.Context, ws, id string) error {
	delete(s.edges, ws+"|"+id)
	return nil
}
func (s *stubRepo) Lineage(_ context.Context, _ string, rk domain.EndpointKind, rid string, _ domain.LineageDirection, _ int) (domain.LineageResult, error) {
	return domain.LineageResult{RootKind: rk, RootID: rid, Hops: []domain.LineageHop{}, Nodes: map[string]domain.OntologyNode{}}, nil
}
func (s *stubRepo) Summary(_ context.Context, ws string) (domain.Summary, error) {
	return domain.Summary{WorkspaceID: ws, TotalNodes: len(s.nodes), TotalEdges: len(s.edges)}, nil
}

func TestOntologyHandlers_ValidationAndFlow(t *testing.T) {
	tb := domain.TBox{
		Version: 1,
		Classes: map[string]domain.ClassSpec{
			"objective":   {},
			"code_entity": {},
		},
		Relations: map[domain.RelationKind]domain.RelationSpec{
			domain.RelRealizedBy: {Domain: []string{"objective"}, Range: []string{"code_entity"}},
		},
	}
	repo := newStubRepo()
	svc := apponto.NewService(repo, repo, tb)
	mux := http.NewServeMux()
	ontohttp.NewHandlers(svc).Register(mux)

	// Missing workspace must fail with 400.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tools/ontology.summary", bytes.NewBufferString(`{}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without workspace, got %d", rec.Code)
	}

	// Upsert node via X-Ukar-Workspace header.
	body, _ := json.Marshal(map[string]any{"id": "OBJ-1", "kind": "objective", "title": "Fast search"})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/tools/ontology.node-upsert", bytes.NewReader(body))
	req.Header.Set("X-Ukar-Workspace", "ws-1")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("upsert status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Invalid TBox edge must return 422.
	badEdge, _ := json.Marshal(map[string]any{
		"workspace_id": "ws-1",
		"from_kind":    "code_entity", "from_id": "pkg.Foo",
		"to_kind": "ontology", "to_id": "OBJ-1",
		"kind": "realized_by",
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/tools/ontology.edge-link", bytes.NewReader(badEdge))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on TBox violation, got %d: %s", rec.Code, rec.Body.String())
	}

	// Query and Summary succeed.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/tools/ontology.query", bytes.NewBufferString(`{"workspace_id":"ws-1"}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("query status=%d", rec.Code)
	}

	// Valid edge link followed by edge-unlink (200) and repeat unlink (404).
	goodEdge, _ := json.Marshal(map[string]any{
		"id":           "edge-1",
		"workspace_id": "ws-1",
		"from_kind":    "ontology", "from_id": "OBJ-1",
		"to_kind": "code_entity", "to_id": "pkg.Foo",
		"kind": "realized_by",
	})
	req = httptest.NewRequest(http.MethodPost, "/tools/ontology.edge-link", bytes.NewReader(goodEdge))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("valid edge-link status=%d body=%s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/tools/ontology.edge-unlink", bytes.NewBufferString(`{"workspace_id":"ws-1","id":"edge-1"}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("edge-unlink status=%d body=%s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/tools/ontology.edge-unlink", bytes.NewBufferString(`{"workspace_id":"ws-1","id":"edge-1"}`)))
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on missing edge-unlink, got %d: %s", w.Code, w.Body.String())
	}
}
