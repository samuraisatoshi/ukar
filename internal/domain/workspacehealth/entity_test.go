package workspacehealth

import (
	"errors"
	"testing"
)

func TestDependencyGraph_AddEdge_SelfDependency(t *testing.T) {
	g := NewDependencyGraph()
	if err := g.AddEdge("ws-a", "ws-a"); !errors.Is(err, ErrSelfDependency) {
		t.Fatalf("expected ErrSelfDependency, got %v", err)
	}
}

func TestDependencyGraph_AddEdge_DirectCycle(t *testing.T) {
	g := NewDependencyGraph()
	if err := g.AddEdge("ws-a", "ws-b"); err != nil {
		t.Fatal(err)
	}
	// Adding ws-b → ws-a would create a cycle
	if err := g.AddEdge("ws-b", "ws-a"); !errors.Is(err, ErrCyclicDependency) {
		t.Fatalf("expected ErrCyclicDependency, got %v", err)
	}
}

func TestDependencyGraph_AddEdge_IndirectCycle(t *testing.T) {
	g := NewDependencyGraph()
	g.AddEdge("ws-a", "ws-b") //nolint:errcheck
	g.AddEdge("ws-b", "ws-c") //nolint:errcheck
	// ws-c → ws-a closes the cycle
	if err := g.AddEdge("ws-c", "ws-a"); !errors.Is(err, ErrCyclicDependency) {
		t.Fatalf("expected ErrCyclicDependency, got %v", err)
	}
}

func TestDependencyGraph_AddEdge_NoCycle(t *testing.T) {
	g := NewDependencyGraph()
	if err := g.AddEdge("ws-a", "ws-b"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := g.AddEdge("ws-b", "ws-c"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDependencyGraph_Dependencies(t *testing.T) {
	g := NewDependencyGraph()
	g.AddNode(WorkspaceNode{ID: "ws-a", Name: "A", Status: StatusHealthy})
	g.AddNode(WorkspaceNode{ID: "ws-b", Name: "B", Status: StatusHealthy})
	g.AddNode(WorkspaceNode{ID: "ws-c", Name: "C", Status: StatusHealthy})
	g.AddEdge("ws-a", "ws-b") //nolint:errcheck
	g.AddEdge("ws-b", "ws-c") //nolint:errcheck

	deps := g.Dependencies("ws-a")
	found := map[string]bool{}
	for _, d := range deps {
		found[d.ID] = true
	}
	if !found["ws-b"] || !found["ws-c"] {
		t.Fatalf("expected ws-b and ws-c in dependencies of ws-a, got %v", deps)
	}
	if found["ws-a"] {
		t.Fatal("ws-a must not be in its own dependencies")
	}
}

func TestDependencyGraph_Dependents(t *testing.T) {
	g := NewDependencyGraph()
	g.AddNode(WorkspaceNode{ID: "ws-a", Name: "A", Status: StatusHealthy})
	g.AddNode(WorkspaceNode{ID: "ws-b", Name: "B", Status: StatusHealthy})
	g.AddNode(WorkspaceNode{ID: "ws-c", Name: "C", Status: StatusHealthy})
	g.AddEdge("ws-a", "ws-c") //nolint:errcheck
	g.AddEdge("ws-b", "ws-c") //nolint:errcheck

	deps := g.Dependents("ws-c")
	found := map[string]bool{}
	for _, d := range deps {
		found[d.ID] = true
	}
	if !found["ws-a"] || !found["ws-b"] {
		t.Fatalf("expected ws-a and ws-b as dependents of ws-c, got %v", deps)
	}
}

func TestDependencyGraph_EmptyGraph(t *testing.T) {
	g := NewDependencyGraph()
	if deps := g.Dependencies("ws-x"); len(deps) != 0 {
		t.Fatalf("expected no deps for unknown workspace, got %v", deps)
	}
	if deps := g.Dependents("ws-x"); len(deps) != 0 {
		t.Fatalf("expected no dependents for unknown workspace, got %v", deps)
	}
}
