package postgres

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// bfsGraph is an edge list with a level fetch that counts the expansions of each node.
type bfsGraph struct {
	edges    [][2]string
	expanded map[string]int
}

func newBfsGraph(edges ...[2]string) *bfsGraph {
	return &bfsGraph{edges: edges, expanded: map[string]int{}}
}

func (g *bfsGraph) fetch(_ context.Context, frontier, visited []string) ([]domainmap.Relation, error) {
	in := func(list []string, s string) bool {
		for _, x := range list {
			if x == s {
				return true
			}
		}
		return false
	}
	for _, f := range frontier {
		g.expanded[f]++
	}
	var out []domainmap.Relation
	for _, e := range g.edges {
		if in(frontier, e[0]) && !in(visited, e[1]) {
			out = append(out, domainmap.Relation{From: e[0], To: e[1], Kind: domainmap.RelationKindCalls})
		}
	}
	return out, nil
}

func (g *bfsGraph) walk(t *testing.T, seed string, depth int) []string {
	t.Helper()
	rels, err := breadthFirst(context.Background(), seed, depth, g.fetch, func(r domainmap.Relation) string { return r.To })
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	nodes := make([]string, 0, len(rels))
	for _, r := range rels {
		nodes = append(nodes, r.To)
	}
	sort.Strings(nodes)
	return nodes
}

func (g *bfsGraph) assertOneExpansionEach(t *testing.T) {
	t.Helper()
	for n, c := range g.expanded {
		if c != 1 {
			t.Fatalf("node %q expanded %d times, want 1", n, c)
		}
	}
}

func bfsEdge(from, to string) [2]string { return [2]string{from, to} }

func TestBreadthFirst_ExactNodeSets(t *testing.T) {
	cases := []struct {
		name  string
		edges [][2]string
		depth int
		want  []string
	}{
		{"cycle", [][2]string{bfsEdge("s", "a"), bfsEdge("a", "b"), bfsEdge("b", "s")}, 5, []string{"a", "b"}},
		{"self-loop", [][2]string{bfsEdge("s", "s"), bfsEdge("s", "a"), bfsEdge("a", "a")}, 5, []string{"a"}},
		{"diamond", [][2]string{bfsEdge("s", "a"), bfsEdge("s", "b"), bfsEdge("a", "c"), bfsEdge("b", "c")}, 5, []string{"a", "b", "c"}},
		{"disconnected", [][2]string{bfsEdge("s", "a"), bfsEdge("x", "y")}, 5, []string{"a"}},
		{"no edges", nil, 5, []string{}},
		{"depth zero", [][2]string{bfsEdge("s", "a")}, 0, []string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := newBfsGraph(c.edges...)
			got := g.walk(t, "s", c.depth)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("nodes: want %v, got %v", c.want, got)
			}
			g.assertOneExpansionEach(t)
		})
	}
}

// A shortcut puts c at distance 1. The long path s-a-b-c must not count c again or push d past the depth.
func TestBreadthFirst_ShortcutUsesMinimumDistance(t *testing.T) {
	g := newBfsGraph(bfsEdge("s", "a"), bfsEdge("a", "b"), bfsEdge("b", "c"), bfsEdge("s", "c"), bfsEdge("c", "d"))
	if got, want := g.walk(t, "s", 2), []string{"a", "b", "c", "d"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("depth 2: want %v, got %v", want, got)
	}
	g.assertOneExpansionEach(t)
	g = newBfsGraph(bfsEdge("s", "a"), bfsEdge("a", "b"), bfsEdge("b", "c"), bfsEdge("s", "c"), bfsEdge("c", "d"))
	if got, want := g.walk(t, "s", 1), []string{"a", "c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("depth 1: want %v, got %v", want, got)
	}
}

// bfsChainedDiamonds builds n diamonds in a chain: s -> (a1,b1) -> c1 -> (a2,b2) -> c2 ...
func bfsChainedDiamonds(n int) [][2]string {
	var edges [][2]string
	prev := "s"
	for i := 1; i <= n; i++ {
		a, b, c := fmt.Sprintf("a%d", i), fmt.Sprintf("b%d", i), fmt.Sprintf("c%d", i)
		edges = append(edges, bfsEdge(prev, a), bfsEdge(prev, b), bfsEdge(a, c), bfsEdge(b, c))
		prev = c
	}
	return edges
}

// 12 chained diamonds have 2^12 paths to the end, but 36 nodes. Each node gives one row and one expansion.
func TestBreadthFirst_TwelveChainedDiamonds(t *testing.T) {
	g := newBfsGraph(bfsChainedDiamonds(12)...)
	rels, err := breadthFirst(context.Background(), "s", 30, g.fetch, func(r domainmap.Relation) string { return r.To })
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if len(rels) != 36 {
		t.Fatalf("rows: want 36, got %d", len(rels))
	}
	g.assertOneExpansionEach(t)
	if len(g.expanded) != 37 {
		t.Fatalf("expanded nodes: want 37 (seed and 36), got %d", len(g.expanded))
	}
}

func TestBreadthFirst_FetchErrorIsReturned(t *testing.T) {
	boom := fmt.Errorf("boom")
	_, err := breadthFirst(context.Background(), "s", 3,
		func(context.Context, []string, []string) ([]domainmap.Relation, error) { return nil, boom },
		func(r domainmap.Relation) string { return r.To })
	if err == nil || !reflect.DeepEqual(err.Error(), "level 1: boom") {
		t.Fatalf("want the level 1 error, got %v", err)
	}
}
