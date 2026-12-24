package deploy

import (
	"errors"
	"testing"
)

func ent(id string, deps ...DependencyRef) DeployEntity {
	return DeployEntity{
		Kind:         KindService,
		ID:           id,
		Source:       SourceDeploy,
		Attributes:   map[string]interface{}{},
		Dependencies: deps,
	}
}

func dep(id string) DependencyRef { return DependencyRef{Kind: KindService, ID: id} }

func buildGraph(entities ...DeployEntity) DeployEntityGraph {
	g := NewDeployEntityGraph()
	for _, e := range entities {
		g = g.AddEntity(e)
	}
	return g
}

func indexOf(order []string, id string) int {
	for i, v := range order {
		if v == id {
			return i
		}
	}
	return -1
}

func TestAddEntityIsImmutable(t *testing.T) {
	base := NewDeployEntityGraph()
	next := base.AddEntity(ent("service:a"))

	if base.Len() != 0 {
		t.Fatalf("AddEntity mutated the receiver: base.Len() = %d, want 0", base.Len())
	}
	if next.Len() != 1 {
		t.Fatalf("returned graph missing entity: next.Len() = %d, want 1", next.Len())
	}
	if _, ok := base.GetEntity("service:a"); ok {
		t.Fatal("entity leaked into the original graph")
	}
	if _, ok := next.GetEntity("service:a"); !ok {
		t.Fatal("entity not present in the returned graph")
	}
}

func TestTopologicalSortOrdersDependenciesFirst(t *testing.T) {
	// service:a depends on service:b depends on service:c.
	g := buildGraph(
		ent("service:a", dep("service:b")),
		ent("service:b", dep("service:c")),
		ent("service:c"),
	)

	order, err := g.TopologicalSort()
	if err != nil {
		t.Fatalf("TopologicalSort returned error: %v", err)
	}
	if len(order) != 3 {
		t.Fatalf("order length = %d, want 3", len(order))
	}
	if indexOf(order, "service:c") > indexOf(order, "service:b") {
		t.Errorf("c must precede b, got %v", order)
	}
	if indexOf(order, "service:b") > indexOf(order, "service:a") {
		t.Errorf("b must precede a, got %v", order)
	}
}

func TestTopologicalSortDetectsCycle(t *testing.T) {
	g := buildGraph(
		ent("service:a", dep("service:b")),
		ent("service:b", dep("service:a")),
	)

	if _, err := g.TopologicalSort(); !errors.Is(err, ErrCyclicDependency) {
		t.Fatalf("expected ErrCyclicDependency, got %v", err)
	}
	if !g.HasCycle() {
		t.Fatal("HasCycle = false, want true")
	}
}

func TestAcyclicGraphHasNoCycle(t *testing.T) {
	g := buildGraph(ent("service:a", dep("service:b")), ent("service:b"))
	if g.HasCycle() {
		t.Fatal("HasCycle = true for an acyclic graph")
	}
}

func TestGetDependenciesResolvesEdges(t *testing.T) {
	g := buildGraph(
		ent("service:a", dep("service:b"), dep("service:missing")),
		ent("service:b"),
	)

	deps := g.GetDependencies("service:a")
	if len(deps) != 1 {
		t.Fatalf("expected 1 resolved dependency, got %d", len(deps))
	}
	if deps[0].ID != "service:b" {
		t.Errorf("resolved dependency = %q, want service:b", deps[0].ID)
	}
}

func TestGetDependentsReturnsReverseEdges(t *testing.T) {
	g := buildGraph(
		ent("service:a", dep("service:c")),
		ent("service:b", dep("service:c")),
		ent("service:c"),
	)

	dependents := g.GetDependents("service:c")
	if len(dependents) != 2 {
		t.Fatalf("expected 2 dependents, got %d", len(dependents))
	}
	if dependents[0].ID != "service:a" || dependents[1].ID != "service:b" {
		t.Errorf("dependents not sorted as expected: %v", dependents)
	}
}

func TestOptionalDependencyDoesNotBlockSort(t *testing.T) {
	g := buildGraph(
		ent("service:a", DependencyRef{Kind: KindService, ID: "service:absent", Optional: true}),
	)

	order, err := g.TopologicalSort()
	if err != nil {
		t.Fatalf("optional missing dependency caused error: %v", err)
	}
	if len(order) != 1 || order[0] != "service:a" {
		t.Errorf("unexpected order %v", order)
	}
}

func TestTopologicalSortIsDeterministic(t *testing.T) {
	g := buildGraph(ent("service:a"), ent("service:b"), ent("service:c"))
	first, err := g.TopologicalSort()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for i := 0; i < 5; i++ {
		again, err := g.TopologicalSort()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for j := range first {
			if first[j] != again[j] {
				t.Fatalf("non-deterministic order: %v vs %v", first, again)
			}
		}
	}
}
