package agentrules

import (
	"reflect"
	"strings"
	"testing"
)

func sized(t *testing.T, name string, chars int, eager bool) Layer {
	t.Helper()
	l, err := NewLayer(name, strings.Repeat("x", chars))
	if err != nil {
		t.Fatal(err)
	}
	if eager {
		l = l.AsEager()
	}
	return l
}

func TestDefaultBudgetHasTheLimitsOfTheCard(t *testing.T) {
	b := DefaultBudget()
	want := map[string]int{"guardrails.md": 600, "AGENTS.md": 400, "CLAUDE.md": 400, "~/AGENTS.md (global)": 600, "MEMORY.md": 2400}
	if !reflect.DeepEqual(b.Layers, want) || b.Eager != 4000 {
		t.Fatalf("budget = %+v, want %v and 4000 for the total", b, want)
	}
}

func TestFindOverrunsLayerAtTheLimitPassesAndOneTokenOverFails(t *testing.T) {
	b := Budget{Layers: map[string]int{"k": 10}}
	if got := FindOverruns([]Layer{sized(t, "k", 40, true)}, b); got != nil {
		t.Fatalf("40 chars are 10 tokens: overruns = %v, want none", got)
	}
	want := []Overrun{{Layer: "k", Tokens: 11, Max: 10}}
	if got := FindOverruns([]Layer{sized(t, "k", 41, true)}, b); !reflect.DeepEqual(got, want) {
		t.Fatalf("41 chars are 11 tokens: overruns = %v, want %v", got, want)
	}
}

func TestFindOverrunsLayerWithoutALimitIsFree(t *testing.T) {
	b := Budget{Layers: map[string]int{"k": 1}}
	if got := FindOverruns([]Layer{sized(t, "other", 4000, false)}, b); got != nil {
		t.Fatalf("overruns = %v, want none for a layer with no limit", got)
	}
}

func TestFindOverrunsEagerTotalCountsEagerLayersOnly(t *testing.T) {
	b := Budget{Eager: 10}
	ls := []Layer{sized(t, "a", 24, true), sized(t, "b", 400, false), sized(t, "c", 12, true)}
	var want []Overrun
	if got := FindOverruns(ls, b); got != nil {
		t.Fatalf("9 eager tokens against 10: overruns = %v, want none (the layer b is on demand)", got)
	}
	ls = append(ls, sized(t, "d", 8, true))
	want = []Overrun{{Layer: EagerTotal, Tokens: 11, Max: 10}}
	if got := FindOverruns(ls, b); !reflect.DeepEqual(got, want) {
		t.Fatalf("overruns = %v, want %v", got, want)
	}
}

func TestFindOverrunsZeroEagerLimitMeansNoLimit(t *testing.T) {
	if got := FindOverruns([]Layer{sized(t, "a", 4000, true)}, Budget{}); got != nil {
		t.Fatalf("overruns = %v, want none when the total has no limit", got)
	}
}

func TestFindOverrunsListsLayersInOrderThenTheTotal(t *testing.T) {
	b := Budget{Layers: map[string]int{"x": 1, "y": 1}, Eager: 2}
	ls := []Layer{sized(t, "y", 8, true), sized(t, "x", 8, true)}
	got := FindOverruns(ls, b)
	if len(got) != 3 || got[0].Layer != "y" || got[1].Layer != "x" || got[2].Layer != EagerTotal {
		t.Fatalf("overruns = %v, want y, x, then the total", got)
	}
}

func TestAuditReportIsNotCleanWhenALayerIsOverBudget(t *testing.T) {
	rep := Audit([]Layer{sized(t, "k", 44, true)}, nil, Budget{Layers: map[string]int{"k": 10}})
	if rep.Clean() || len(rep.Overruns) != 1 {
		t.Fatalf("report = %+v, want one overrun and not clean", rep)
	}
}
