//go:build integration

package postgres_test

// Traversal rules of CD-DOMAINMAP-INVARIANTS T07 on the real SQL. Model:
// obsidian-vault/13-Formal-Specs/CD-DOMAINMAP-INVARIANTS-BLAST/report.md.

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func seedEdges(t *testing.T, rr *postgres.PgRelationRepo, ws string, edges [][2]string) {
	t.Helper()
	for _, e := range edges {
		if err := rr.Save(context.Background(), testRelation(ws, e[0], e[1], domainmap.RelationKindCalls)); err != nil {
			t.Fatalf("save %v: %v", e, err)
		}
	}
}

func walkNodes(t *testing.T, rr *postgres.PgRelationRepo, ws, seed string, depth int, backward bool) []string {
	t.Helper()
	var (
		rels []domainmap.Relation
		err  error
	)
	if backward {
		rels, err = rr.Ancestors(context.Background(), ws, seed, nil, depth)
	} else {
		rels, err = rr.Descendants(context.Background(), ws, seed, nil, depth)
	}
	if err != nil {
		t.Fatalf("walk %q: %v", seed, err)
	}
	nodes := make([]string, 0, len(rels))
	for _, r := range rels {
		if backward {
			nodes = append(nodes, r.From)
		} else {
			nodes = append(nodes, r.To)
		}
	}
	sort.Strings(nodes)
	return nodes
}

func TestTraversalSQL_ExactNodeSets(t *testing.T) {
	_, _, rr := dmBoot(t)
	cases := []struct {
		name  string
		edges [][2]string
		want  []string
	}{
		{"cycle", [][2]string{{"s", "a"}, {"a", "b"}, {"b", "s"}}, []string{"a", "b"}},
		{"self-loop", [][2]string{{"s", "s"}, {"s", "a"}, {"a", "a"}}, []string{"a"}},
		{"diamond", [][2]string{{"s", "a"}, {"s", "b"}, {"a", "c"}, {"b", "c"}}, []string{"a", "b", "c"}},
		{"disconnected", [][2]string{{"s", "a"}, {"x", "y"}}, []string{"a"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ws := "ws-trav-" + c.name
			seedEdges(t, rr, ws, c.edges)
			if got := walkNodes(t, rr, ws, "s", 10, false); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("descendants: want %v, got %v", c.want, got)
			}
			rev := make([][2]string, len(c.edges))
			for i, e := range c.edges {
				rev[i] = [2]string{e[1], e[0]}
			}
			seedEdges(t, rr, ws+"-rev", rev)
			if got := walkNodes(t, rr, ws+"-rev", "s", 10, true); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("ancestors: want %v, got %v", c.want, got)
			}
		})
	}
}

func TestTraversalSQL_ShortcutAndChainedDiamonds(t *testing.T) {
	_, _, rr := dmBoot(t)
	seedEdges(t, rr, "ws-trav-short", [][2]string{{"s", "a"}, {"a", "b"}, {"b", "c"}, {"s", "c"}, {"c", "d"}})
	if got, want := walkNodes(t, rr, "ws-trav-short", "s", 1, false), []string{"a", "c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("shortcut depth 1: want %v, got %v", want, got)
	}

	var edges [][2]string
	prev := "s"
	for i := 1; i <= 12; i++ {
		a, b, c := fmt.Sprintf("a%d", i), fmt.Sprintf("b%d", i), fmt.Sprintf("c%d", i)
		edges = append(edges, [2]string{prev, a}, [2]string{prev, b}, [2]string{a, c}, [2]string{b, c})
		prev = c
	}
	seedEdges(t, rr, "ws-trav-dia", edges)
	got := walkNodes(t, rr, "ws-trav-dia", "s", 30, false)
	if len(got) != 36 {
		t.Fatalf("12 chained diamonds: want 36 rows, got %d", len(got))
	}
	for i := 1; i < len(got); i++ {
		if got[i] == got[i-1] {
			t.Fatalf("node %q is in the result twice", got[i])
		}
	}
}
