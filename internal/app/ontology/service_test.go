package ontology_test

import (
	"context"
	"errors"
	"testing"

	apponto "github.com/samuraisatoshi/ukar/internal/app/ontology"
	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	tboxloader "github.com/samuraisatoshi/ukar/internal/ontology"
)

type memOntoRepo struct {
	nodes map[string]domain.OntologyNode
	edges map[string]domain.OntologyEdge
}

func newMemOntoRepo() *memOntoRepo {
	return &memOntoRepo{
		nodes: make(map[string]domain.OntologyNode),
		edges: make(map[string]domain.OntologyEdge),
	}
}

func key(ws, id string) string { return ws + "|" + id }

func (m *memOntoRepo) UpsertNode(_ context.Context, n domain.OntologyNode) error {
	m.nodes[key(n.WorkspaceID, n.ID)] = n
	return nil
}

func (m *memOntoRepo) GetNode(_ context.Context, ws, id string) (domain.OntologyNode, error) {
	n, ok := m.nodes[key(ws, id)]
	if !ok {
		return domain.OntologyNode{}, domain.ErrNotFound
	}
	return n, nil
}

func (m *memOntoRepo) ListNodes(_ context.Context, ws string, f domain.NodeFilter) ([]domain.OntologyNode, error) {
	var out []domain.OntologyNode
	for _, n := range m.nodes {
		if n.WorkspaceID != ws {
			continue
		}
		if f.Kind != "" && n.Kind != f.Kind {
			continue
		}
		out = append(out, n)
	}
	return out, nil
}

func (m *memOntoRepo) DeleteNode(_ context.Context, ws, id string) error {
	delete(m.nodes, key(ws, id))
	return nil
}

func (m *memOntoRepo) UpsertEdge(_ context.Context, e domain.OntologyEdge) error {
	m.edges[key(e.WorkspaceID, e.ID)] = e
	return nil
}

func (m *memOntoRepo) GetEdge(_ context.Context, ws, id string) (domain.OntologyEdge, error) {
	e, ok := m.edges[key(ws, id)]
	if !ok {
		return domain.OntologyEdge{}, domain.ErrNotFound
	}
	return e, nil
}

func (m *memOntoRepo) ListEdges(_ context.Context, ws string, f domain.EdgeFilter) ([]domain.OntologyEdge, error) {
	var out []domain.OntologyEdge
	for _, e := range m.edges {
		if e.WorkspaceID != ws {
			continue
		}
		if f.FromID != "" && e.FromID != f.FromID {
			continue
		}
		if f.Status != "" && e.Status != f.Status {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

func (m *memOntoRepo) UpdateEdgeStatus(_ context.Context, ws, id string, st domain.LifecycleStatus, th string) error {
	e, ok := m.edges[key(ws, id)]
	if !ok {
		return domain.ErrNotFound
	}
	e.Status = st
	if th != "" {
		e.TargetHash = th
	}
	m.edges[key(ws, id)] = e
	return nil
}

func (m *memOntoRepo) DeleteEdge(_ context.Context, ws, id string) error {
	delete(m.edges, key(ws, id))
	return nil
}

func (m *memOntoRepo) Lineage(_ context.Context, ws string, rk domain.EndpointKind, rid string, _ domain.LineageDirection, _ int) (domain.LineageResult, error) {
	res := domain.LineageResult{RootKind: rk, RootID: rid, Nodes: make(map[string]domain.OntologyNode)}
	for _, e := range m.edges {
		if e.WorkspaceID == ws && ((e.FromKind == rk && e.FromID == rid) || (e.ToKind == rk && e.ToID == rid)) {
			res.Hops = append(res.Hops, domain.LineageHop{Depth: 1, Direction: "downstream", Edge: e})
			if n, ok := m.nodes[key(ws, e.FromID)]; ok {
				res.Nodes[n.ID] = n
			}
			if n, ok := m.nodes[key(ws, e.ToID)]; ok {
				res.Nodes[n.ID] = n
			}
		}
	}
	return res, nil
}

func (m *memOntoRepo) Summary(_ context.Context, ws string) (domain.Summary, error) {
	s := domain.Summary{WorkspaceID: ws, NodesByKind: map[domain.NodeKind]int{}, NodesByStat: map[string]int{}, EdgesByKind: map[string]int{}, EdgesByStat: map[string]int{}}
	for _, n := range m.nodes {
		if n.WorkspaceID == ws {
			s.TotalNodes++
		}
	}
	for _, e := range m.edges {
		if e.WorkspaceID == ws {
			s.TotalEdges++
		}
	}
	return s, nil
}

func TestService_LinkValidationAndLineage(t *testing.T) {
	tb, err := tboxloader.LoadDomainTBox()
	if err != nil {
		t.Fatalf("LoadDomainTBox: %v", err)
	}
	repo := newMemOntoRepo()
	svc := apponto.NewService(repo, repo, tb)
	ctx := context.Background()

	_, err = svc.UpsertNode(ctx, apponto.UpsertNodeInput{
		ID: "OBJ-1", WorkspaceID: "ws-1", Kind: domain.NodeObjective, Title: "Keep audit trail",
	})
	if err != nil {
		t.Fatalf("upsert obj: %v", err)
	}
	_, err = svc.UpsertNode(ctx, apponto.UpsertNodeInput{
		ID: "BR-1", WorkspaceID: "ws-1", Kind: domain.NodeBusinessRule, Title: "Log all mutations",
	})
	if err != nil {
		t.Fatalf("upsert rule: %v", err)
	}

	if _, err := svc.LinkEdge(ctx, apponto.LinkEdgeInput{
		WorkspaceID: "ws-1",
		FromKind:    domain.EndpointOntology, FromID: "BR-1",
		ToKind: domain.EndpointOntology, ToID: "OBJ-1",
		Kind: domain.RelProtects,
	}); err != nil {
		t.Fatalf("valid link failed: %v", err)
	}

	if _, err := svc.LinkEdge(ctx, apponto.LinkEdgeInput{
		WorkspaceID: "ws-1",
		FromKind:    domain.EndpointOntology, FromID: "OBJ-1",
		ToKind: domain.EndpointCodeEntity, ToID: "pkg.Foo",
		Kind: domain.RelEnforcedBy,
	}); !errors.Is(err, domain.ErrTBoxViolation) {
		t.Fatalf("expected ErrTBoxViolation, got %v", err)
	}

	lin, err := svc.Lineage(ctx, "ws-1", domain.EndpointOntology, "BR-1", domain.DirectionBoth, 2)
	if err != nil || len(lin.Hops) != 1 {
		t.Fatalf("unexpected lineage: len=%d err=%v", len(lin.Hops), err)
	}

	edgeID := lin.Hops[0].Edge.ID
	if err := svc.UnlinkEdge(ctx, "ws-1", edgeID); err != nil {
		t.Fatalf("UnlinkEdge failed: %v", err)
	}
	if err := svc.UnlinkEdge(ctx, "ws-1", edgeID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on second unlink, got %v", err)
	}
}
