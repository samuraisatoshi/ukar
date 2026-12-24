package kbapp

// CD-GROOMING-DET-POLICY-VERSION: the card shape rule in the groom steps follows the card policy of the workspace.
// Policy v1 gives the previous answers (see the golden file). Policy v2 adds the rule to the groom steps only.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func policyV1(context.Context) bool { return false }
func policyV2(context.Context) bool { return true }

func decodeAction(t *testing.T, name string, raw json.RawMessage) kanban.Action {
	t.Helper()
	var a kanban.Action
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Fatalf("%s: decode %s: %v", name, raw, err)
	}
	return a
}

// TestGovernanceNextStep_ExplicitV1MatchesTheGoldenFile: a service whose check says v1 gives the previous answers.
func TestGovernanceNextStep_ExplicitV1MatchesTheGoldenFile(t *testing.T) {
	goldenNextStepCheck(t, goldenNextStepAnswers(t, func(s *GovernanceService) { s.WithCardPolicyV2(policyV1) }))
}

// sufficientForV2 gives a card what a sufficient card has (CD-GROOMING-DET-CARD-SUFFICIENCY): a title, a description
// of at least 40 characters, a ref that ends in .md and 2 criteria. Under v2 a card in grooming that lacks one of
// these gets another groom step, so a test that compares v2 with v1 uses sufficient cards.
func sufficientForV2(c kanban.Card) kanban.Card {
	c.Title = "A card that says what it is about"
	if n := len(c.Description); n < 40 {
		c.Description += strings.Repeat(".", 40-n)
	}
	c.ScopeDoc = "12-Scope-Docs/x.md"
	c.Criteria = append([]kanban.Criterion(nil), c.Criteria...)
	for len(c.Criteria) < kanban.MinCriteria {
		c.Criteria = append(c.Criteria, kanban.Criterion{Description: "a criterion"})
	}
	return c
}

// TestGovernanceNextStep_V2AddsTheRuleToTheGroomStepsOnly compares each answer under v2 with the one under v1, for
// sufficient cards.
func TestGovernanceNextStep_V2AddsTheRuleToTheGroomStepsOnly(t *testing.T) {
	v1 := goldenNextStepAnswersFor(t, func(s *GovernanceService) { s.WithCardPolicyV2(policyV1) }, sufficientForV2)
	v2 := goldenNextStepAnswersFor(t, func(s *GovernanceService) { s.WithCardPolicyV2(policyV2) }, sufficientForV2)
	rule := kanban.CardShapeRule()
	withRule := 0
	for name, raw1 := range v1 {
		a1, a2 := decodeAction(t, name, raw1), decodeAction(t, name, v2[name])
		// The groom intents are written out here, not taken from TeachesCardShape: the test must not follow a change of it.
		if a1.Intent == "groom" || a1.Intent == "grooming-validate" {
			withRule++
			if a2.Description != a1.Description+" "+rule {
				t.Errorf("%s: v2 description = %q, want the v1 text plus the rule", name, a2.Description)
			}
			a2.Description = a1.Description // every other field must be equal
		} else if strings.Contains(a2.Description, rule) {
			t.Errorf("%s: v2 put the rule in a step that is not a groom step: %q", name, a2.Description)
		}
		if string(mustJSON(t, a1)) != string(mustJSON(t, a2)) {
			t.Errorf("%s: v2 changed more than the description:\n v1 %s\n v2 %s", name, mustJSON(t, a1), mustJSON(t, a2))
		}
	}
	if withRule < 4 {
		t.Fatalf("only %d groom steps in the cases: the test would pass with no rule at all", withRule)
	}
}

func mustJSON(t *testing.T, v interface{}) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestGovernanceNextStep_PolicyChangeAppliesAtOnce: the check is read for each answer, so an owner change
// of the workspace policy applies with no restart and no new service.
func TestGovernanceNextStep_PolicyChangeAppliesAtOnce(t *testing.T) {
	ctx := context.Background()
	v2 := false
	svc, cr, _ := newGovSvc()
	svc.WithCardPolicyV2(func(context.Context) bool { return v2 })
	if err := cr.SaveCard(ctx, goldenCardIn(kanban.StatusBacklog, nil)); err != nil {
		t.Fatal(err)
	}
	rule := kanban.CardShapeRule()
	for i, want := range []bool{false, true, false, true} {
		v2 = want
		act, err := svc.NextStep(ctx, "CD-GOLDEN-1")
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(act.Description, rule); got != want {
			t.Fatalf("answer %d: rule present = %v, want %v (%q)", i, got, want, act.Description)
		}
	}
}

// TestGovernanceNextStep_ReadsThePolicyOnlyForAGroomStep: a doing card costs no policy read.
func TestGovernanceNextStep_ReadsThePolicyOnlyForAGroomStep(t *testing.T) {
	ctx := context.Background()
	calls := 0
	svc, cr, _ := newGovSvc()
	svc.WithCardPolicyV2(func(context.Context) bool { calls++; return true })
	_ = cr.SaveCard(ctx, goldenCardIn(kanban.StatusDoing, nil))
	if _, err := svc.NextStep(ctx, "CD-GOLDEN-1"); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("the policy was read %d times for a doing card, want 0", calls)
	}
	_ = cr.SaveCard(ctx, goldenCardIn(kanban.StatusBacklog, nil))
	if _, err := svc.NextStep(ctx, "CD-GOLDEN-1"); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("the policy was read %d times for a backlog card, want 1", calls)
	}
}

// TestGovernanceNextStep_AnErrorPassesUnchangedAndSkipsThePolicy: an unknown card keeps its error.
func TestGovernanceNextStep_AnErrorPassesUnchangedAndSkipsThePolicy(t *testing.T) {
	calls := 0
	svc, _, _ := newGovSvc()
	svc.WithCardPolicyV2(func(context.Context) bool { calls++; return true })
	if _, err := svc.NextStep(context.Background(), "CD-NONE"); err == nil {
		t.Fatal("want an error for an unknown card")
	}
	if calls != 0 {
		t.Fatalf("the policy was read %d times after an error, want 0", calls)
	}
}

// TestGovernanceValidate_FollowsThePolicyToo: Validate is the same answer as NextStep.
func TestGovernanceValidate_FollowsThePolicyToo(t *testing.T) {
	ctx := context.Background()
	svc, cr, _ := newGovSvc()
	svc.WithCardPolicyV2(policyV2)
	_ = cr.SaveCard(ctx, goldenCardIn(kanban.StatusBacklog, nil))
	act, err := svc.Validate(ctx, "CD-GOLDEN-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(act.Description, kanban.CardShapeRule()) {
		t.Fatalf("Validate under v2 has no rule: %q", act.Description)
	}
}
