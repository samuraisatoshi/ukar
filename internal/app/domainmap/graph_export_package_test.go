package dmapp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// A package entity has its folder as its file (CD-DOMAINMAP-INVARIANTS T08). The graph must not count it.
func TestGraphExportService_BuildGraph_SkipsPackageEntities(t *testing.T) {
	pkgA := domainmap.CodeEntity{FQN: "pkg/a", File: "internal/app/kanban", WorkspaceID: "ws-test", Kind: domainmap.EntityKindPackage}
	pkgB := domainmap.CodeEntity{FQN: "pkg/b", File: "internal/domain/kanban", WorkspaceID: "ws-test", Kind: domainmap.EntityKindPackage}
	entities := &gxFakeEntities{items: []domainmap.CodeEntity{
		pkgA, pkgB,
		gxEntity("pkg/a.Foo", "internal/app/kanban/foo.go"),
	}}
	relations := &gxFakeRelations{items: []domainmap.Relation{
		gxRelation("pkg/a", "pkg/b", domainmap.RelationKindImports),
	}}
	got, err := NewGraphExportService(entities, relations).BuildGraph(context.Background(), "ws-test", GraphExportOptions{})
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	if len(got.Nodes) != 1 || got.Nodes[0].ID != "internal/app/kanban" || got.Nodes[0].Count != 1 {
		t.Fatalf("want one node internal/app/kanban with count 1, got %+v", got.Nodes)
	}
	if len(got.Edges) != 0 {
		t.Fatalf("want no edge, got %+v", got.Edges)
	}
}
