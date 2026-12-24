package kanban

import (
	"reflect"
	"testing"
)

func TestCardOntologyRefs_RoundTrip(t *testing.T) {
	c := Card{ID: "CD-1"}
	c.SetOntologyRefs(CardOntologyRefs{
		ProblemRef:    "PROB-1",
		ObjectiveRef:  "OBJ-1",
		RuleRefs:      []string{"BR-1", "BR-2", "BR-1"},
		InvariantRefs: []string{"INV-1"},
	})
	got := c.OntologyRefs()
	if got.ProblemRef != "PROB-1" || got.ObjectiveRef != "OBJ-1" {
		t.Fatalf("unexpected refs: %+v", got)
	}
	if !reflect.DeepEqual(got.RuleRefs, []string{"BR-1", "BR-2"}) {
		t.Fatalf("expected deduplicated rule refs, got %v", got.RuleRefs)
	}
	if !reflect.DeepEqual(got.InvariantRefs, []string{"INV-1"}) {
		t.Fatalf("expected invariant refs, got %v", got.InvariantRefs)
	}

	c.MergeRuleRef("BR-3")
	c.MergeRuleRef("BR-2")
	got = c.OntologyRefs()
	if !reflect.DeepEqual(got.RuleRefs, []string{"BR-1", "BR-2", "BR-3"}) {
		t.Fatalf("expected merged rule refs, got %v", got.RuleRefs)
	}
}

func TestExtractRuleTagFromCriterion(t *testing.T) {
	cases := []struct {
		desc string
		want string
	}{
		{"[BR-ONTO-1] Enforce edge direction", "BR-ONTO-1"},
		{"  [INV-SAFE-02] Keep bounded contexts isolated", "INV-SAFE-02"},
		{"Plain criterion without tag", ""},
	}
	for _, tc := range cases {
		if got := ExtractRuleTagFromCriterion(tc.desc); got != tc.want {
			t.Errorf("ExtractRuleTagFromCriterion(%q) = %q, want %q", tc.desc, got, tc.want)
		}
	}
}
