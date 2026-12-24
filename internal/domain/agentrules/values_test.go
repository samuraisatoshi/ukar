package agentrules

import (
	"errors"
	"reflect"
	"testing"
)

func TestNewValueRuleRefusesBadInput(t *testing.T) {
	cases := []struct {
		name     string
		rule     string
		patterns []string
	}{
		{"no name", "", []string{`(a)`}},
		{"no pattern", "r", nil},
		{"bad pattern", "r", []string{`(a`}},
		{"no capture group", "r", []string{`a`}},
		{"two capture groups", "r", []string{`(a)(b)`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := NewValueRule(c.rule, c.patterns...); !errors.Is(err, ErrInvalid) {
				t.Fatalf("error = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestValueRuleValuesAreDistinctInOrderOfAppearance(t *testing.T) {
	r, err := NewValueRule("n", `n=(\d+)`, `m=(\d+)`)
	if err != nil || r.Name() != "n" {
		t.Fatalf("rule = %q, error = %v", r.Name(), err)
	}
	if got, want := r.Values("n=2 n=1 n=2 m=3"), []string{"2", "1", "3"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("values = %v, want %v", got, want)
	}
}

func ruleByName(t *testing.T, name string) ValueRule {
	t.Helper()
	for _, r := range DefaultValueRules() {
		if r.Name() == name {
			return r
		}
	}
	t.Fatalf("no default rule %q", name)
	return ValueRule{}
}

func TestDefaultRulesHaveTheThreeKnownSettings(t *testing.T) {
	var names []string
	for _, r := range DefaultValueRules() {
		names = append(names, r.Name())
	}
	if want := []string{"lines-per-file", "commit-format", "trunk-branch"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("rules = %v, want %v", names, want)
	}
}

// The texts below are the real sentences of the files at the time of the audit.
func TestDefaultRulesReadTheRealPhrases(t *testing.T) {
	cases := []struct {
		rule, text string
		want       []string
	}{
		{"lines-per-file", "Keep SOLID+DDD and ≤550 LOC/file.", []string{"550"}},
		{"lines-per-file", "LOC ≤ 550 / file — split by SRP before limit.", []string{"550"}},
		{"lines-per-file", "LOC ≤540 por arquivo-fonte.", []string{"540"}},
		{"lines-per-file", "R5: no file has more than 540 lines.", []string{"540"}},
		{"lines-per-file", "at most 20 words and at most 600 tokens", nil},
		// The phrases of the canonical files and of the kernel: the number comes before the words.
		{"lines-per-file", "Keep each source file at 540 lines or fewer.", []string{"540"}},
		{"lines-per-file", "A source file has 550 lines at most.", []string{"550"}},
		{"lines-per-file", "A file of 550 lines or less is fine.", []string{"550"}},
		{"lines-per-file", "Each file has 540 lines per file at the most.", []string{"540"}},
		{"lines-per-file", "The first 200 lines of the index load at each start.", nil},
		{"lines-per-file", "A reply has 12 lines or fewer.", nil},
		{"commit-format", "Commit: Add X (CD-XXX) | Fix Y (CD-XXX).", []string{"Add X (CD-XXX)"}},
		{"commit-format", "Commit message references the card: `<verb>(CD-XXX): summary`.", []string{"<verb>(CD-XXX):"}},
		{"commit-format", "After coding: commit <verb>(CD-XXX): …; update vault.", []string{"<verb>(CD-XXX):"}},
		{"trunk-branch", "sprint/SP-XXX → feature/CD-XXX-… → dev → staging → master (release).", []string{"master"}},
		{"trunk-branch", "Branch model: `dev -> staging -> main`.", []string{"main"}},
		{"trunk-branch", "Never commit to `main`.", nil},
	}
	for _, c := range cases {
		if got := ruleByName(t, c.rule).Values(c.text); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s on %q = %v, want %v", c.rule, c.text, got, c.want)
		}
	}
}

func TestFindConflictsSeededFaultsAreFoundForEachRule(t *testing.T) {
	ls := layersOf(t,
		"global", "LOC ≤ 550 / file. Commit: Add X (CD-XXX). dev → staging → master (release).",
		"ukar", "Commit message: `<verb>(CD-XXX): summary`. Branch model: dev -> staging -> main.",
		"org", "LOC ≤540 por arquivo.",
		"test", "R5: no file has more than 540 lines.")
	got := FindConflicts(ls, DefaultValueRules())
	if len(got) != 3 {
		t.Fatalf("conflicts = %v, want 3", got)
	}
	if got[0].Rule != "commit-format" || got[1].Rule != "lines-per-file" || got[2].Rule != "trunk-branch" {
		t.Fatalf("rules = %s %s %s, want them sorted by name", got[0].Rule, got[1].Rule, got[2].Rule)
	}
	wantLines := []ConflictValue{{"540", []string{"org", "test"}}, {"550", []string{"global"}}}
	if !reflect.DeepEqual(got[1].Values, wantLines) {
		t.Fatalf("lines-per-file values = %v, want %v", got[1].Values, wantLines)
	}
}

func TestFindConflictsSameValueEverywhereIsNotAConflict(t *testing.T) {
	ls := layersOf(t, "a", "LOC ≤ 540 / file. dev -> staging -> main.", "b", "no file has more than 540 lines. dev → staging → main.")
	if got := FindConflicts(ls, DefaultValueRules()); got != nil {
		t.Fatalf("conflicts = %v, want none", got)
	}
}

func TestFindConflictsOneLayerWithTwoValuesIsAConflict(t *testing.T) {
	ls := layersOf(t, "a", "LOC ≤ 540 / file. Later: LOC ≤ 550 / file.")
	if got := FindConflicts(ls, DefaultValueRules()); len(got) != 1 || got[0].Rule != "lines-per-file" {
		t.Fatalf("conflicts = %v, want one on lines-per-file", got)
	}
}

func TestWithExpectedReturnsACopyAndKeepsTheOriginal(t *testing.T) {
	base, _ := NewValueRule("n", `n=(\d+)`)
	decided := base.WithExpected(" 540 ")
	if base.Expected() != "" || decided.Expected() != "540" || decided.Name() != "n" {
		t.Fatalf("base %q, decided %q: want an empty one and 540 (trimmed)", base.Expected(), decided.Expected())
	}
}

func TestDefaultRulesCarryTheThreeDecisions(t *testing.T) {
	want := map[string]string{"lines-per-file": "540", "commit-format": "Add X (CD-XXX)", "trunk-branch": "main"}
	for _, r := range DefaultValueRules() {
		if r.Expected() != want[r.Name()] {
			t.Errorf("%s decided %q, want %q", r.Name(), r.Expected(), want[r.Name()])
		}
	}
}

func TestFindConflictsOneLayerWithTheWrongValueIsAConflict(t *testing.T) {
	// The real case: every layer says 550 and the decision is 540.
	ls := layersOf(t, "guardrails.md", "Keep SOLID+DDD and ≤550 LOC/file.", "global", "LOC ≤ 550 / file.")
	got := FindConflicts(ls, DefaultValueRules())
	if len(got) != 1 || got[0].Rule != "lines-per-file" || got[0].Expected != "540" {
		t.Fatalf("conflicts = %v, want one on lines-per-file with the decision 540", got)
	}
	if want := []ConflictValue{{"550", []string{"guardrails.md", "global"}}}; !reflect.DeepEqual(got[0].Values, want) {
		t.Fatalf("values = %v, want %v", got[0].Values, want)
	}
}

func TestFindConflictsTheDecidedValueIsNotAConflict(t *testing.T) {
	ls := layersOf(t, "a", "LOC ≤ 540 / file. Commit: Add X (CD-XXX). dev → staging → main.")
	if got := FindConflicts(ls, DefaultValueRules()); got != nil {
		t.Fatalf("conflicts = %v, want none", got)
	}
}

func TestFindConflictsSilentLayersAreNotAConflict(t *testing.T) {
	ls := layersOf(t, "a", "A rule that says nothing about the settings.")
	if got := FindConflicts(ls, DefaultValueRules()); got != nil {
		t.Fatalf("conflicts = %v, want none when no layer states a value", got)
	}
}

func TestFindConflictsRuleWithNoDecisionNeedsTwoValues(t *testing.T) {
	r, _ := NewValueRule("n", `n=(\d+)`)
	if got := FindConflicts(layersOf(t, "a", "n=1", "b", "n=1"), []ValueRule{r}); got != nil {
		t.Fatalf("one value: conflicts = %v, want none", got)
	}
	if got := FindConflicts(layersOf(t, "a", "n=1", "b", "n=2"), []ValueRule{r}); len(got) != 1 || got[0].Expected != "" {
		t.Fatalf("two values: conflicts = %v, want one with no decision", got)
	}
}

func TestMustRulePanicsOnABadPattern(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("mustRule did not panic on a pattern with no capture group")
		}
	}()
	mustRule("bad", "1", `no group`)
}
