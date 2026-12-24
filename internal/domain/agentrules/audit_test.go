package agentrules

import (
	"reflect"
	"strings"
	"testing"
)

func TestAuditMeasuresEachLayerInTheGivenOrder(t *testing.T) {
	ls := layersOf(t, "B.md", strings.Repeat("x", 8), "A.md", strings.Repeat("y", 9))
	rep := Audit(ls, nil, Budget{})
	want := []LayerSize{{"B.md", 8, 2, false}, {"A.md", 9, 3, false}}
	if !reflect.DeepEqual(rep.Sizes, want) || rep.TotalChars != 17 || rep.TotalTokens != 5 {
		t.Fatalf("sizes = %v, total %d chars %d tokens: want %v, 17, 5", rep.Sizes, rep.TotalChars, rep.TotalTokens, want)
	}
}

func TestAuditCleanLayersGiveACleanReport(t *testing.T) {
	ls := layersOf(t, "A.md", "First rule that has enough words here.", "B.md", "Second rule that has enough words here.")
	if rep := Audit(ls, DefaultValueRules(), DefaultBudget()); !rep.Clean() {
		t.Fatalf("report = %+v, want clean", rep)
	}
}

func TestAuditDuplicateOrConflictMakesTheReportDirty(t *testing.T) {
	dup := layersOf(t, "A.md", "Write all agent text in English please.", "B.md", "Write all agent text in English please.")
	if rep := Audit(dup, DefaultValueRules(), Budget{}); rep.Clean() || len(rep.Duplicates) != 1 {
		t.Fatalf("report = %+v, want one duplicate and not clean", rep)
	}
	con := layersOf(t, "A.md", "LOC ≤ 550 / file.", "B.md", "LOC ≤ 540 / file.")
	if rep := Audit(con, DefaultValueRules(), Budget{}); rep.Clean() || len(rep.Conflicts) != 1 {
		t.Fatalf("report = %+v, want one conflict and not clean", rep)
	}
}

func TestAuditNoLayersGiveAnEmptyCleanReport(t *testing.T) {
	if rep := Audit(nil, DefaultValueRules(), DefaultBudget()); !rep.Clean() || len(rep.Sizes) != 0 || rep.TotalTokens != 0 {
		t.Fatalf("report = %+v, want empty and clean", rep)
	}
}

func TestAuditCountsTheEagerLayersApart(t *testing.T) {
	a, _ := NewLayer("A.md", strings.Repeat("x", 8))
	b, _ := NewLayer("B.md", strings.Repeat("y", 9))
	c, _ := NewLayer("C.md", strings.Repeat("z", 4))
	rep := Audit([]Layer{a.AsEager(), b, c.AsEager()}, nil, Budget{})
	if rep.EagerChars != 12 || rep.EagerTokens != 3 || rep.TotalChars != 21 || rep.TotalTokens != 6 {
		t.Fatalf("eager %d chars %d tokens, total %d chars %d tokens: want 12, 3, 21, 6", rep.EagerChars, rep.EagerTokens, rep.TotalChars, rep.TotalTokens)
	}
	if !rep.Sizes[0].Eager || rep.Sizes[1].Eager || !rep.Sizes[2].Eager {
		t.Fatalf("sizes = %v, want the first and the third eager", rep.Sizes)
	}
}
