package secsurface

import (
	"reflect"
	"testing"
	"time"
)

func TestFindAttackPathsOpenAndClosed(t *testing.T) {
	g := PathGraph{
		Nodes: map[string]PathNode{"open": {Entry: true}, "closed": {Entry: true}, "auth": {Auth: true}, "db": {Sink: true}, "db2": {Sink: true}},
		Edges: map[string][]string{"open": {"svc"}, "svc": {"db", "sa"}, "sa": {"db2"}, "closed": {"auth"}, "auth": {"db"}},
	}
	got, err := FindAttackPaths(g, 5)
	if err != nil {
		t.Fatal(err)
	}
	want := []PathSearch{
		{Entry: "closed"},
		{Entry: "open", Paths: []AttackPath{
			{Entry: "open", Sink: "db", Nodes: []string{"open", "svc", "db"}},
			{Entry: "open", Sink: "db2", Nodes: []string{"open", "svc", "sa", "db2"}},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestFindAttackPathsEdgeCases(t *testing.T) {
	// A cycle ends the walk; the test fails by timeout when it does not.
	cycle := PathGraph{Nodes: map[string]PathNode{"e": {Entry: true}}, Edges: map[string][]string{"e": {"a"}, "a": {"b"}, "b": {"a", "e"}}}
	done := make(chan []PathSearch, 1)
	go func() { r, _ := FindAttackPaths(cycle, MaxAttackPathDepth); done <- r }()
	select {
	case r := <-done:
		if len(r) != 1 || len(r[0].Paths) != 0 || r[0].Truncated {
			t.Errorf("a cycle with no sink: %+v", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a cycle did not end the walk")
	}
	chain := PathGraph{Nodes: map[string]PathNode{"e": {Entry: true}, "db": {Sink: true}}, Edges: map[string][]string{"e": {"a"}, "a": {"b"}, "b": {"db"}}}
	if r, _ := FindAttackPaths(chain, 2); len(r[0].Paths) != 0 || !r[0].Truncated {
		t.Errorf("a sink past the depth limit is truncated, never safe: %+v", r)
	}
	if r, _ := FindAttackPaths(chain, 3); len(r[0].Paths) != 1 || r[0].Truncated {
		t.Errorf("a sink at the depth limit is found: %+v", r)
	}
	authPast := PathGraph{Nodes: map[string]PathNode{"e": {Entry: true}, "auth": {Auth: true}}, Edges: map[string][]string{"e": {"auth"}}}
	if r, _ := FindAttackPaths(authPast, 1); r[0].Truncated {
		t.Error("no hop past the limit means no truncation")
	}
	self := PathGraph{Nodes: map[string]PathNode{"h": {Entry: true, Sink: true}, "m": {Entry: true, Sink: true, Auth: true}}}
	if r, _ := FindAttackPaths(self, 1); len(r[0].Paths) != 1 || r[0].Paths[0].Nodes[0] != "h" || len(r[1].Paths) != 0 {
		t.Errorf("an entry that is a sink is a one-node path, unless it is auth: %+v", r)
	}
	for _, d := range []int{0, MaxAttackPathDepth + 1} {
		if _, err := FindAttackPaths(chain, d); err == nil {
			t.Errorf("depth %d must be refused", d)
		}
	}
}

// The shortest path is reported, and it does not depend on the order of the edges.
func TestFindAttackPathsShortestAndStable(t *testing.T) {
	g := PathGraph{Nodes: map[string]PathNode{"e": {Entry: true}, "db": {Sink: true}},
		Edges: map[string][]string{"e": {"z", "a"}, "a": {"b"}, "b": {"db"}, "z": {"db"}}}
	r, _ := FindAttackPaths(g, 5)
	if !reflect.DeepEqual(r[0].Paths[0].Nodes, []string{"e", "z", "db"}) {
		t.Errorf("shortest path: %+v", r[0].Paths)
	}
}

func TestAttackPathParams(t *testing.T) {
	ok := map[string]string{"graph": "infra", "max_depth": "8"}
	if g, d, err := AttackPathParams(ok); err != nil || g != AttackGraphInfra || d != 8 {
		t.Errorf("valid params: %s %d %v", g, d, err)
	}
	for _, p := range []map[string]string{{"graph": "net", "max_depth": "8"}, {"graph": "code"}, {"graph": "code", "max_depth": "33"}, {"graph": "code", "max_depth": "x"}} {
		if err := validateAttackPath("c", p); err == nil {
			t.Errorf("params %v must be refused", p)
		}
	}
}
