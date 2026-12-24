package memoryindex

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

// manyEntries makes n memories with a long description, so that the hooks must be cut for the index to fit.
func manyEntries(t *testing.T, n int) []ds.Entry {
	t.Helper()
	out := make([]ds.Entry, 0, n)
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("feedback-memory-%03d-topic", i)
		desc := fmt.Sprintf("Memory number %d keeps a rule about the work of the agents, with a reason and a way to apply it in a session", i)
		e, err := ds.NewEntry(name+".md", name, desc, ds.KindFeedback, fmt.Sprintf("opening of memory %03d", i))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

func planOf(t *testing.T, n int, b ds.Budget) Plan {
	t.Helper()
	r := newRebuilder(t, fakeSource{entries: manyEntries(t, n)}, b)
	p, err := r.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPlanFitsTheHooksToTheTargetForNinetyAndOneHundredThirtyMemories(t *testing.T) {
	target := ds.FitTarget(ds.DefaultBudget().MaxTokens)
	p90, p130 := planOf(t, 90, ds.DefaultBudget()), planOf(t, 130, ds.DefaultBudget())
	for n, p := range map[int]Plan{90: p90, 130: p130} {
		if p.Tokens > target || !p.WithinBudget() || p.Options.HookChars < ds.MinHookChars || p.Options.HookChars > ds.MaxHookChars {
			t.Fatalf("%d memories: tokens %d (target %d), hook %d, overruns %v", n, p.Tokens, target, p.Options.HookChars, p.Overruns)
		}
	}
	if p130.Options.HookChars >= p90.Options.HookChars {
		t.Fatalf("130 memories have a hook of %d and 90 memories a hook of %d: more memories must give shorter hooks", p130.Options.HookChars, p90.Options.HookChars)
	}
	if p90.Shape() != ds.ShapePlain {
		t.Fatalf("shape = %s, want plain", p90.Shape())
	}
}

func TestPlanWithRoomKeepsTheLongestHook(t *testing.T) {
	p := planOf(t, 5, ds.DefaultBudget())
	if p.Options.HookChars != ds.MaxHookChars {
		t.Fatalf("5 memories fit with room to spare: hook = %d, want %d", p.Options.HookChars, ds.MaxHookChars)
	}
}

func TestPlanWithNoTokenLimitUsesTheLongestHook(t *testing.T) {
	if p := planOf(t, 130, ds.Budget{}); p.Options.HookChars != ds.MaxHookChars || p.Runway != 0 {
		t.Fatalf("hook = %d, runway = %d: no limit means the longest hook and no runway", p.Options.HookChars, p.Runway)
	}
}

func TestPlanWithAFixedHookLengthDoesNotFit(t *testing.T) {
	o := ds.DefaultOptions()
	o.FitMax = 0
	o.HookChars = 33
	r, err := NewRebuilder(fakeSource{entries: manyEntries(t, 130)}, o, ds.DefaultBudget())
	if err != nil {
		t.Fatal(err)
	}
	p, err := r.Plan(context.Background())
	if err != nil || p.Options.HookChars != 33 {
		t.Fatalf("hook = %d, error = %v: with no FitMax the hook length is the one of the options", p.Options.HookChars, err)
	}
}

func TestPlanOfFourHundredMemoriesUsesTheShortestHookAndBreaksTheBudget(t *testing.T) {
	p := planOf(t, 400, ds.DefaultBudget())
	if p.Options.HookChars != ds.MinHookChars || p.WithinBudget() || p.Runway != 0 {
		t.Fatalf("hook = %d, within budget = %v, runway = %d", p.Options.HookChars, p.WithinBudget(), p.Runway)
	}
}

func TestRebuildRefusesWithTheCauseWhenEvenTheShortestHookDoesNotFit(t *testing.T) {
	s, sink, _ := setup(t, manyEntries(t, 400), "", &fakeEmbedder{vec: wordVec}, ds.DefaultBudget())
	for _, confirm := range []bool{false, true} {
		res, err := s.Rebuild(context.Background(), "WS", RebuildRequest{Confirm: confirm, MinTop3: 0.01})
		if confirm && !errors.Is(err, ds.ErrRefused) || !confirm && err != nil {
			t.Fatalf("confirm %v: error = %v", confirm, err)
		}
		var budget string
		for _, g := range res.Gates {
			if strings.Contains(g, "over its budget") {
				budget = g
			}
		}
		for _, want := range []string{"even the shortest hook (10 characters)", "for 400 memories", "archive or merge memories"} {
			if !strings.Contains(budget, want) {
				t.Errorf("confirm %v: the budget gate %q does not say %q", confirm, budget, want)
			}
		}
	}
	if sink.calls() != 0 {
		t.Fatal("a refused rebuild wrote the index")
	}
}

func TestTheBudgetGateDoesNotAdviseToArchiveWhenAShorterHookStillExists(t *testing.T) {
	rep := Report{Proposed: Proposal{HookChars: 25, Tokens: 2500, Entries: 100, Overruns: []ds.Overrun{{What: "tokens", Got: 2500, Max: 2400}}}, Retrieval: &RetrievalPair{Proposed: 1}}
	g := gates(rep, DefaultMinTop3, nil)
	if len(g) != 1 || strings.Contains(g[0], "archive") {
		t.Fatalf("gates = %v: a hook of 25 characters can still be cut, so no advice to archive", g)
	}
	rep.Proposed.HookChars = ds.MinHookChars
	rep.Proposed.Overruns = []ds.Overrun{{What: "characters of line 7", Got: 130, Max: 120}}
	if g := gates(rep, DefaultMinTop3, nil); len(g) != 1 || strings.Contains(g[0], "archive") {
		t.Fatalf("gates = %v: a line that is too long is not a reason to archive memories", g)
	}
}

// magnet makes the lines of the first three memories the best lines for every opening. The other lines are then never in the top 3.
func magnet(s string) []float64 {
	if strings.HasPrefix(s, "- ") && (strings.Contains(s, "feedback-memory-000") || strings.Contains(s, "feedback-memory-001") || strings.Contains(s, "feedback-memory-002")) {
		return []float64{1, 0}
	}
	if strings.HasPrefix(s, "- ") {
		return []float64{0, 1}
	}
	return []float64{1, 0}
}

func TestTheRetrievalGateStillRefusesAPlanThatTheFitMadeInsideTheBudget(t *testing.T) {
	s, sink, _ := setup(t, manyEntries(t, 130), "", &fakeEmbedder{vec: magnet}, ds.DefaultBudget())
	res, err := s.Rebuild(context.Background(), "WS", RebuildRequest{Confirm: true})
	if !errors.Is(err, ds.ErrRefused) || len(res.Gates) != 1 || !strings.Contains(res.Gates[0], "the retrieval of the proposed index is") {
		t.Fatalf("gates = %v, error = %v: want one refusal, from the retrieval gate", res.Gates, err)
	}
	if strings.Contains(res.Gates[0], "over its budget") || res.Report.Proposed.Tokens > ds.FitTarget(2400) || sink.calls() != 0 {
		t.Fatalf("the fit kept the plan inside the budget, so only the retrieval may refuse: %+v, writes %d", res.Report.Proposed, sink.calls())
	}
}

func TestTheAuditShowsTheHookLengthTheShapeAndTheRunway(t *testing.T) {
	s, _, _ := setup(t, manyEntries(t, 90), "", &fakeEmbedder{vec: wordVec}, ds.DefaultBudget())
	rep, err := s.Audit(context.Background(), "WS", false)
	p := planOf(t, 90, ds.DefaultBudget())
	if err != nil || rep.Proposed.HookChars != p.Options.HookChars || rep.Proposed.Shape != ds.ShapePlain || rep.Proposed.Runway != p.Runway {
		t.Fatalf("proposal = %+v, error = %v, plan hook %d runway %d", rep.Proposed, err, p.Options.HookChars, p.Runway)
	}
	o := ds.DefaultOptions()
	o.Shape = ds.ShapeLink
	r, err := NewRebuilder(fakeSource{entries: manyEntries(t, 90)}, o, ds.DefaultBudget())
	if err != nil {
		t.Fatal(err)
	}
	if lp, _ := r.Plan(context.Background()); lp.Shape() != ds.ShapeLink || lp.Options.HookChars >= p.Options.HookChars {
		t.Fatalf("link plan: shape %s hook %d, plain hook %d: the link shape has a longer line, so a shorter hook", lp.Shape(), lp.Options.HookChars, p.Options.HookChars)
	}
}

func TestAnIndexThatGrewPastTheBudgetIsBroughtBackInsideTheTarget(t *testing.T) {
	// The current index has long link lines, as Claude Code writes them. A rebuild shortens the hooks to fit.
	var b strings.Builder
	b.WriteString("# Memory index\n\n")
	for _, e := range manyEntries(t, 130) {
		fmt.Fprintf(&b, "- [%s](%s) — %s\n", e.Label(), e.File(), e.Description())
	}
	s, _, _ := setup(t, manyEntries(t, 130), b.String(), &fakeEmbedder{vec: wordVec}, ds.DefaultBudget())
	rep, err := s.Audit(context.Background(), "WS", false)
	if err != nil || len(rep.Current.Overruns) == 0 || rep.Current.Tokens <= 2400 {
		t.Fatalf("current = %+v, error = %v: want an index over its budget", rep.Current, err)
	}
	if rep.Proposed.Tokens > ds.FitTarget(2400) || len(rep.Proposed.Overruns) != 0 {
		t.Fatalf("proposed = %+v: the rebuild must bring the index inside the target", rep.Proposed)
	}
}
