package dmapp_test

import (
	"context"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ---------------------------------------------------------------------------
// impactFakeGraph — in-memory RelationGraph for ImpactService tests
// ---------------------------------------------------------------------------

// impactFakeGraph is an in-memory implementation of domainmap.RelationGraph.
// It performs a BFS from the seed FQN, respecting maxDepth and tracking visited
// nodes to prevent cycles — mirroring the cycle-safe CTE in PgRelationRepo.
type impactFakeGraph struct {
	// edges maps from_fqn → []Relation (directed adjacency list)
	edges map[string][]domainmap.Relation
}

var _ domainmap.RelationGraph = (*impactFakeGraph)(nil)

// Descendants performs a BFS over the in-memory edge graph.
func (g *impactFakeGraph) Descendants(
	_ context.Context,
	_ string, // workspaceID ignored in fake
	fqn string,
	kinds []domainmap.RelationKind,
	maxDepth int,
) ([]domainmap.Relation, error) {
	if maxDepth <= 0 {
		return []domainmap.Relation{}, nil
	}

	// Build a kind filter set (nil → accept all).
	kindsSet := make(map[domainmap.RelationKind]struct{}, len(kinds))
	allKinds := len(kinds) == 0
	for _, k := range kinds {
		kindsSet[k] = struct{}{}
	}

	type bfsItem struct {
		fqn   string
		depth int
	}

	var result []domainmap.Relation
	// visited prevents re-expansion of nodes seen in the current BFS path,
	// exactly as the CTE's path[] array does in Postgres.
	visited := map[string]struct{}{fqn: {}}
	queue := []bfsItem{{fqn: fqn, depth: 0}}

	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]

		if curr.depth >= maxDepth {
			continue // depth limit reached — do not expand this node
		}

		for _, rel := range g.edges[curr.fqn] {
			if !allKinds {
				if _, ok := kindsSet[rel.Kind]; !ok {
					continue
				}
			}
			result = append(result, rel)
			if _, seen := visited[rel.To]; !seen {
				visited[rel.To] = struct{}{}
				queue = append(queue, bfsItem{fqn: rel.To, depth: curr.depth + 1})
			}
		}
	}
	return result, nil
}

// Ancestors performs a BFS over the REVERSE of the in-memory edge graph —
// the mirror of Descendants, walking edges backward (by rel.To instead of
// rel.From) and collecting rel.From at each hop instead of rel.To.
func (g *impactFakeGraph) Ancestors(
	_ context.Context,
	_ string, // workspaceID ignored in fake
	fqn string,
	kinds []domainmap.RelationKind,
	maxDepth int,
) ([]domainmap.Relation, error) {
	if maxDepth <= 0 {
		return []domainmap.Relation{}, nil
	}

	kindsSet := make(map[domainmap.RelationKind]struct{}, len(kinds))
	allKinds := len(kinds) == 0
	for _, k := range kinds {
		kindsSet[k] = struct{}{}
	}

	// reverse maps to_fqn → []Relation (edges pointing INTO to_fqn), the
	// inverse of g.edges (from_fqn → []Relation). Built once per call — the
	// fake is test-scale, so O(E) rebuild per call is not a concern.
	reverse := make(map[string][]domainmap.Relation)
	for _, rels := range g.edges {
		for _, rel := range rels {
			reverse[rel.To] = append(reverse[rel.To], rel)
		}
	}

	type bfsItem struct {
		fqn   string
		depth int
	}

	var result []domainmap.Relation
	visited := map[string]struct{}{fqn: {}}
	queue := []bfsItem{{fqn: fqn, depth: 0}}

	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]

		if curr.depth >= maxDepth {
			continue
		}

		for _, rel := range reverse[curr.fqn] {
			if !allKinds {
				if _, ok := kindsSet[rel.Kind]; !ok {
					continue
				}
			}
			result = append(result, rel)
			if _, seen := visited[rel.From]; !seen {
				visited[rel.From] = struct{}{}
				queue = append(queue, bfsItem{fqn: rel.From, depth: curr.depth + 1})
			}
		}
	}
	return result, nil
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

// impactNewGraph builds an impactFakeGraph from a variadic list of Relation edges.
func impactNewGraph(relations ...domainmap.Relation) *impactFakeGraph {
	g := &impactFakeGraph{edges: make(map[string][]domainmap.Relation)}
	for _, r := range relations {
		g.edges[r.From] = append(g.edges[r.From], r)
	}
	return g
}

// impactContains returns true iff target is present in fqns.
func impactContains(fqns []string, target string) bool {
	for _, f := range fqns {
		if f == target {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

// TestImpact_LinearGraph_FullDepth verifies that Impact(A) on A→B→C with
// maxDepth=2 returns both B and C.
func TestImpact_LinearGraph_FullDepth(t *testing.T) {
	graph := impactNewGraph(
		makeRelation("A", "B", domainmap.RelationKindCalls),
		makeRelation("B", "C", domainmap.RelationKindCalls),
	)
	svc := dmapp.NewImpactService(graph)

	got, err := svc.Impact(context.Background(), "ws", "A", nil, 2)
	if err != nil {
		t.Fatalf("Impact: %v", err)
	}
	if !impactContains(got, "B") {
		t.Errorf("expected B in impact set, got %v", got)
	}
	if !impactContains(got, "C") {
		t.Errorf("expected C in impact set, got %v", got)
	}
	if len(got) != 2 {
		t.Errorf("expected exactly 2 impacted FQNs, got %d: %v", len(got), got)
	}
}

// TestImpact_LinearGraph_MaxDepth1 verifies that maxDepth=1 stops at the first hop.
func TestImpact_LinearGraph_MaxDepth1(t *testing.T) {
	graph := impactNewGraph(
		makeRelation("A", "B", domainmap.RelationKindCalls),
		makeRelation("B", "C", domainmap.RelationKindCalls),
	)
	svc := dmapp.NewImpactService(graph)

	got, err := svc.Impact(context.Background(), "ws", "A", nil, 1)
	if err != nil {
		t.Fatalf("Impact: %v", err)
	}
	if !impactContains(got, "B") {
		t.Errorf("expected B in impact set, got %v", got)
	}
	if impactContains(got, "C") {
		t.Errorf("C must NOT appear with maxDepth=1, got %v", got)
	}
	if len(got) != 1 {
		t.Errorf("expected exactly 1 impacted FQN with maxDepth=1, got %d: %v", len(got), got)
	}
}

// TestImpact_CyclicGraph_NoInfiniteLoop verifies that a cyclic graph (A→B→A)
// does not cause an infinite loop and terminates correctly.
func TestImpact_CyclicGraph_NoInfiniteLoop(t *testing.T) {
	graph := impactNewGraph(
		makeRelation("A", "B", domainmap.RelationKindCalls),
		makeRelation("B", "A", domainmap.RelationKindCalls), // cycle back
	)
	svc := dmapp.NewImpactService(graph)

	// Large maxDepth to stress the cycle guard.
	got, err := svc.Impact(context.Background(), "ws", "A", nil, 100)
	if err != nil {
		t.Fatalf("Impact on cyclic graph: %v", err)
	}
	// B must be in the result; A may or may not be (cycle edge B→A has To=A).
	if !impactContains(got, "B") {
		t.Errorf("expected B in impact set of cyclic graph, got %v", got)
	}
	// Most importantly: the function returned (no infinite loop). The test
	// completing at all is the primary assertion.
}

// TestImpact_MaxDepthZero returns empty slice immediately.
func TestImpact_MaxDepthZero(t *testing.T) {
	graph := impactNewGraph(
		makeRelation("A", "B", domainmap.RelationKindCalls),
	)
	svc := dmapp.NewImpactService(graph)

	got, err := svc.Impact(context.Background(), "ws", "A", nil, 0)
	if err != nil {
		t.Fatalf("Impact: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected empty result for maxDepth=0, got %v", got)
	}
}

// TestImpact_NoEdges returns empty slice when the starting node has no edges.
func TestImpact_NoEdges(t *testing.T) {
	graph := impactNewGraph() // empty graph
	svc := dmapp.NewImpactService(graph)

	got, err := svc.Impact(context.Background(), "ws", "A", nil, 5)
	if err != nil {
		t.Fatalf("Impact: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected empty result for isolated node, got %v", got)
	}
}

// TestCrossImpact_CommonNode verifies that CrossImpact returns the intersection
// when two FQNs share a downstream node.
//
//	Graph (direct edges only):
//	  A→B, A→C   (A impacts {B,C})
//	  D→B, D→E   (D impacts {B,E})
//	  Intersection = {B}
func TestCrossImpact_CommonNode(t *testing.T) {
	graph := impactNewGraph(
		makeRelation("A", "B", domainmap.RelationKindCalls),
		makeRelation("A", "C", domainmap.RelationKindCalls),
		makeRelation("D", "B", domainmap.RelationKindCalls),
		makeRelation("D", "E", domainmap.RelationKindCalls),
	)
	svc := dmapp.NewImpactService(graph)

	// A impacts {B, C}; D impacts {B, E}; intersection = {B}
	got, err := svc.CrossImpact(context.Background(), "ws", "A", "D", nil, 2)
	if err != nil {
		t.Fatalf("CrossImpact: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("want intersection={B}, got %v", got)
	}
	if !impactContains(got, "B") {
		t.Errorf("expected B in intersection, got %v", got)
	}
}

// TestCrossImpact_EmptyIntersection verifies the empty-intersection case.
func TestCrossImpact_EmptyIntersection(t *testing.T) {
	graph := impactNewGraph(
		makeRelation("A", "B", domainmap.RelationKindCalls),
		makeRelation("C", "D", domainmap.RelationKindCalls),
	)
	svc := dmapp.NewImpactService(graph)

	// A impacts {B}; C impacts {D}; intersection = {}
	got, err := svc.CrossImpact(context.Background(), "ws", "A", "C", nil, 5)
	if err != nil {
		t.Fatalf("CrossImpact: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected empty intersection, got %v", got)
	}
}

// TestCrossImpact_DeepSharedDescendant verifies that CrossImpact finds nodes
// that are shared at depth > 1.
//
//	A→X→Z, B→Y→Z  (Z is a deep shared descendant)
func TestCrossImpact_DeepSharedDescendant(t *testing.T) {
	graph := impactNewGraph(
		makeRelation("A", "X", domainmap.RelationKindCalls),
		makeRelation("X", "Z", domainmap.RelationKindCalls),
		makeRelation("B", "Y", domainmap.RelationKindCalls),
		makeRelation("Y", "Z", domainmap.RelationKindCalls),
	)
	svc := dmapp.NewImpactService(graph)

	got, err := svc.CrossImpact(context.Background(), "ws", "A", "B", nil, 2)
	if err != nil {
		t.Fatalf("CrossImpact: %v", err)
	}
	if !impactContains(got, "Z") {
		t.Errorf("expected Z in deep intersection, got %v", got)
	}
}

// ---------------------------------------------------------------------------
// Dependents — reverse-direction counterpart of Impact
// ---------------------------------------------------------------------------

// TestDependents_LinearGraph_FullDepth verifies that Dependents(C) on
// A→B→C with maxDepth=2 returns both A and B.
func TestDependents_LinearGraph_FullDepth(t *testing.T) {
	graph := impactNewGraph(
		makeRelation("A", "B", domainmap.RelationKindCalls),
		makeRelation("B", "C", domainmap.RelationKindCalls),
	)
	svc := dmapp.NewImpactService(graph)

	got, err := svc.Dependents(context.Background(), "ws", "C", nil, 2)
	if err != nil {
		t.Fatalf("Dependents: %v", err)
	}
	if !impactContains(got, "A") {
		t.Errorf("expected A in dependents set, got %v", got)
	}
	if !impactContains(got, "B") {
		t.Errorf("expected B in dependents set, got %v", got)
	}
	if len(got) != 2 {
		t.Errorf("expected exactly 2 dependent FQNs, got %d: %v", len(got), got)
	}
}

// TestDependents_LinearGraph_MaxDepth1 verifies that maxDepth=1 stops at the
// first hop upstream.
func TestDependents_LinearGraph_MaxDepth1(t *testing.T) {
	graph := impactNewGraph(
		makeRelation("A", "B", domainmap.RelationKindCalls),
		makeRelation("B", "C", domainmap.RelationKindCalls),
	)
	svc := dmapp.NewImpactService(graph)

	got, err := svc.Dependents(context.Background(), "ws", "C", nil, 1)
	if err != nil {
		t.Fatalf("Dependents: %v", err)
	}
	if !impactContains(got, "B") {
		t.Errorf("expected B in dependents set, got %v", got)
	}
	if impactContains(got, "A") {
		t.Errorf("A must NOT appear with maxDepth=1, got %v", got)
	}
	if len(got) != 1 {
		t.Errorf("expected exactly 1 dependent FQN with maxDepth=1, got %d: %v", len(got), got)
	}
}

// TestDependents_CyclicGraph_NoInfiniteLoop verifies that a cyclic graph
// (A→B→A) does not cause an infinite loop and terminates correctly.
func TestDependents_CyclicGraph_NoInfiniteLoop(t *testing.T) {
	graph := impactNewGraph(
		makeRelation("A", "B", domainmap.RelationKindCalls),
		makeRelation("B", "A", domainmap.RelationKindCalls), // cycle back
	)
	svc := dmapp.NewImpactService(graph)

	// Large maxDepth to stress the cycle guard.
	got, err := svc.Dependents(context.Background(), "ws", "A", nil, 100)
	if err != nil {
		t.Fatalf("Dependents on cyclic graph: %v", err)
	}
	if !impactContains(got, "B") {
		t.Errorf("expected B in dependents set of cyclic graph, got %v", got)
	}
	// Most importantly: the function returned (no infinite loop). The test
	// completing at all is the primary assertion.
}

// TestDependents_MaxDepthZero returns empty slice immediately.
func TestDependents_MaxDepthZero(t *testing.T) {
	graph := impactNewGraph(
		makeRelation("A", "B", domainmap.RelationKindCalls),
	)
	svc := dmapp.NewImpactService(graph)

	got, err := svc.Dependents(context.Background(), "ws", "B", nil, 0)
	if err != nil {
		t.Fatalf("Dependents: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected empty result for maxDepth=0, got %v", got)
	}
}

// TestDependents_NoEdges returns empty slice when the target node has no
// incoming edges.
func TestDependents_NoEdges(t *testing.T) {
	graph := impactNewGraph() // empty graph
	svc := dmapp.NewImpactService(graph)

	got, err := svc.Dependents(context.Background(), "ws", "A", nil, 5)
	if err != nil {
		t.Fatalf("Dependents: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected empty result for isolated node, got %v", got)
	}
}
