package dmapp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// gxFakeEntities — in-memory EntityReader for GraphExportService tests.
type gxFakeEntities struct{ items []domainmap.CodeEntity }

var _ domainmap.EntityReader = (*gxFakeEntities)(nil)

func (f *gxFakeEntities) Get(_ context.Context, fqn, ws string) (domainmap.CodeEntity, error) {
	for _, e := range f.items {
		if e.FQN == fqn && e.WorkspaceID == ws {
			return e, nil
		}
	}
	return domainmap.CodeEntity{}, domainmap.ErrNotFound
}

func (f *gxFakeEntities) List(_ context.Context, ws string) ([]domainmap.CodeEntity, error) {
	out := make([]domainmap.CodeEntity, 0, len(f.items))
	for _, e := range f.items {
		if e.WorkspaceID == ws {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *gxFakeEntities) ListByFile(_ context.Context, ws, file string) ([]domainmap.CodeEntity, error) {
	out := make([]domainmap.CodeEntity, 0, len(f.items))
	for _, e := range f.items {
		if e.WorkspaceID == ws && e.File == file {
			out = append(out, e)
		}
	}
	return out, nil
}

// gxFakeRelations — in-memory RelationReader for GraphExportService tests.
type gxFakeRelations struct{ items []domainmap.Relation }

var _ domainmap.RelationReader = (*gxFakeRelations)(nil)

func (f *gxFakeRelations) Get(_ context.Context, from, to string, kind domainmap.RelationKind) (domainmap.Relation, error) {
	for _, r := range f.items {
		if r.From == from && r.To == to && r.Kind == kind {
			return r, nil
		}
	}
	return domainmap.Relation{}, domainmap.ErrNotFound
}

func (f *gxFakeRelations) List(_ context.Context, ws string) ([]domainmap.Relation, error) {
	out := make([]domainmap.Relation, 0, len(f.items))
	for _, r := range f.items {
		if r.WorkspaceID == ws {
			out = append(out, r)
		}
	}
	return out, nil
}

func gxEntity(fqn, file string) domainmap.CodeEntity {
	return domainmap.CodeEntity{FQN: fqn, File: file, WorkspaceID: "ws-test", Kind: domainmap.EntityKindFunc}
}

func gxRelation(from, to string, kind domainmap.RelationKind) domainmap.Relation {
	r, _ := domainmap.NewRelation(from, to, kind, domainmap.ConfidenceExtracted, nil)
	r.WorkspaceID = "ws-test"
	return r
}

func TestGraphExportService_BuildGraph_AggregatesByPackageDirectory(t *testing.T) {
	entities := &gxFakeEntities{items: []domainmap.CodeEntity{
		gxEntity("pkg/a.Foo", "internal/app/kanban/foo.go"),
		gxEntity("pkg/a.Bar", "internal/app/kanban/bar.go"),
		gxEntity("pkg/b.Baz", "internal/domain/kanban/baz.go"),
	}}
	relations := &gxFakeRelations{items: []domainmap.Relation{
		gxRelation("pkg/a.Foo", "pkg/b.Baz", domainmap.RelationKindCalls),
	}}
	svc := NewGraphExportService(entities, relations)

	got, err := svc.BuildGraph(context.Background(), "ws-test", GraphExportOptions{})
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}

	if len(got.Nodes) != 2 {
		t.Fatalf("want 2 package-nodes, got %d: %+v", len(got.Nodes), got.Nodes)
	}
	var appNode, domainNode *GraphNode
	for i := range got.Nodes {
		switch got.Nodes[i].ID {
		case "internal/app/kanban":
			appNode = &got.Nodes[i]
		case "internal/domain/kanban":
			domainNode = &got.Nodes[i]
		}
	}
	if appNode == nil || domainNode == nil {
		t.Fatalf("expected both package nodes present, got %+v", got.Nodes)
	}
	if appNode.Count != 2 {
		t.Errorf("internal/app/kanban count = %d, want 2 (Foo+Bar)", appNode.Count)
	}
	if domainNode.Count != 1 {
		t.Errorf("internal/domain/kanban count = %d, want 1 (Baz)", domainNode.Count)
	}
	if appNode.Group != "internal/app" {
		t.Errorf("appNode.Group = %q, want %q (default cluster_depth=2)", appNode.Group, "internal/app")
	}
	if domainNode.Group != "internal/domain" {
		t.Errorf("domainNode.Group = %q, want %q", domainNode.Group, "internal/domain")
	}

	if len(got.Edges) != 1 {
		t.Fatalf("want 1 cross-package edge, got %d: %+v", len(got.Edges), got.Edges)
	}
	e := got.Edges[0]
	if e.Source != "internal/app/kanban" || e.Target != "internal/domain/kanban" || e.Kind != "calls" || e.Weight != 1 {
		t.Errorf("unexpected edge: %+v", e)
	}
}

func TestGraphExportService_BuildGraph_ExcludesSelfLoopEdges(t *testing.T) {
	entities := &gxFakeEntities{items: []domainmap.CodeEntity{
		gxEntity("pkg/a.Foo", "internal/app/kanban/foo.go"),
		gxEntity("pkg/a.Bar", "internal/app/kanban/bar.go"),
	}}
	relations := &gxFakeRelations{items: []domainmap.Relation{
		gxRelation("pkg/a.Foo", "pkg/a.Bar", domainmap.RelationKindCalls),
	}}
	svc := NewGraphExportService(entities, relations)

	got, err := svc.BuildGraph(context.Background(), "ws-test", GraphExportOptions{})
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	if len(got.Edges) != 0 {
		t.Errorf("want 0 edges (within-package relation is a self-loop), got %d: %+v", len(got.Edges), got.Edges)
	}
	if len(got.Nodes) != 1 || got.Nodes[0].Count != 2 {
		t.Errorf("want 1 node with count=2, got %+v", got.Nodes)
	}
}

func TestGraphExportService_BuildGraph_MaxNodesSelectsTopByCount(t *testing.T) {
	entities := &gxFakeEntities{items: []domainmap.CodeEntity{
		gxEntity("a.A1", "pkg/a/x.go"), gxEntity("a.A2", "pkg/a/y.go"), gxEntity("a.A3", "pkg/a/z.go"),
		gxEntity("b.B1", "pkg/b/x.go"), gxEntity("b.B2", "pkg/b/y.go"),
		gxEntity("c.C1", "pkg/c/x.go"),
	}}
	svc := NewGraphExportService(entities, &gxFakeRelations{})

	got, err := svc.BuildGraph(context.Background(), "ws-test", GraphExportOptions{MaxNodes: 2})
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	if len(got.Nodes) != 2 {
		t.Fatalf("want 2 nodes (max_nodes=2), got %d: %+v", len(got.Nodes), got.Nodes)
	}
	ids := map[string]bool{}
	for _, n := range got.Nodes {
		ids[n.ID] = true
	}
	if !ids["pkg/a"] || !ids["pkg/b"] {
		t.Errorf("want top-2 by count (pkg/a count=3, pkg/b count=2), got %+v", got.Nodes)
	}
	if ids["pkg/c"] {
		t.Errorf("pkg/c (count=1) should have been excluded by max_nodes, got %+v", got.Nodes)
	}
}

func TestGraphExportService_BuildGraph_ClusterDepthConfigurable(t *testing.T) {
	entities := &gxFakeEntities{items: []domainmap.CodeEntity{
		gxEntity("a.A", "internal/app/kanban/foo.go"),
	}}
	svc := NewGraphExportService(entities, &gxFakeRelations{})

	got, err := svc.BuildGraph(context.Background(), "ws-test", GraphExportOptions{ClusterDepth: 1})
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	if len(got.Nodes) != 1 || got.Nodes[0].Group != "internal" {
		t.Errorf("want group=%q with cluster_depth=1, got %+v", "internal", got.Nodes)
	}
}

func TestGraphExportService_BuildGraph_EmptyWorkspaceReturnsEmptyNonNilSlices(t *testing.T) {
	svc := NewGraphExportService(&gxFakeEntities{}, &gxFakeRelations{})

	got, err := svc.BuildGraph(context.Background(), "ws-empty", GraphExportOptions{})
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	if got.Nodes == nil || len(got.Nodes) != 0 {
		t.Errorf("want non-nil empty Nodes, got %+v", got.Nodes)
	}
	if got.Edges == nil || len(got.Edges) != 0 {
		t.Errorf("want non-nil empty Edges, got %+v", got.Edges)
	}
}
