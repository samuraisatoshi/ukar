package kbapp

// CD-GROOMING-DET-POLICY-VERSION: golden tests of the next-step answer under card policy v1.
// The golden file records what GovernanceService.NextStep answered BEFORE the epic EP-GROOMING-DETERMINISM,
// for a card in each status and in each state of the grooming gates. It was made by running this file with
// -update-golden at revision 85f40f5f. A workspace on policy v1 must keep these answers byte for byte.
// This file must compile at that old revision: it uses only the API that existed there.

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

var updateGolden = flag.Bool("update-golden", false, "write the golden file of card policy v1 instead of comparing with it")

type nextStepGoldenCase struct {
	name  string
	card  kanban.Card
	gates []gateSeed // grooming gates that exist for the card
}

type gateSeed struct {
	name   string
	status kanban.GateStatus
}

func goldenCriteria(n int) []kanban.Criterion {
	out := make([]kanban.Criterion, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, kanban.Criterion{Description: "the criterion " + string(rune('a'+i)) + " is checked"})
	}
	return out
}

func goldenCardIn(status kanban.CardStatus, mutate func(*kanban.Card)) kanban.Card {
	c := kanban.Card{ID: "CD-GOLDEN-1", Title: "golden card", Status: status, Description: "A short description."}
	if mutate != nil {
		mutate(&c)
	}
	return c
}

func nextStepGoldenCases() []nextStepGoldenCase {
	groomed := func(c *kanban.Card) { c.ScopeDoc = "[[scope-doc]]"; c.Criteria = goldenCriteria(2) }
	long := strings.Repeat("x", 300)
	return []nextStepGoldenCase{
		{"backlog", goldenCardIn(kanban.StatusBacklog, nil), nil},
		{"grooming_not_groomed", goldenCardIn(kanban.StatusGrooming, nil), nil},
		{"grooming_groomed_by_scope_doc", goldenCardIn(kanban.StatusGrooming, groomed), nil},
		{"grooming_groomed_by_long_description", goldenCardIn(kanban.StatusGrooming, func(c *kanban.Card) { c.Description = long; c.Criteria = goldenCriteria(2) }), nil},
		{"grooming_with_pending_gate", goldenCardIn(kanban.StatusGrooming, groomed), []gateSeed{{"ac-completeness", kanban.GatePending}}},
		{"grooming_with_passed_gate", goldenCardIn(kanban.StatusGrooming, groomed), []gateSeed{{"ac-completeness", kanban.GatePassed}}},
		{"ready_not_groomed", goldenCardIn(kanban.StatusReady, nil), nil},
		{"ready_groomed_no_sprint", goldenCardIn(kanban.StatusReady, groomed), nil},
		{"ready_groomed_sprint_agent", goldenCardIn(kanban.StatusReady, func(c *kanban.Card) { groomed(c); c.SprintID = "SP-1"; c.Agent = "agent" }), nil},
		{"doing", goldenCardIn(kanban.StatusDoing, nil), nil},
		{"doing_with_failed_approach_words", goldenCardIn(kanban.StatusDoing, func(c *kanban.Card) { c.Description = "A first tentativa falhou, so we use a workaround." }), nil},
		{"review", goldenCardIn(kanban.StatusReview, nil), nil},
		{"blocked", goldenCardIn(kanban.StatusBlocked, nil), nil},
		{"tested_criteria_not_met", goldenCardIn(kanban.StatusTested, groomed), nil},
		{"tested_criteria_met", goldenCardIn(kanban.StatusTested, func(c *kanban.Card) {
			groomed(c)
			for i := range c.Criteria {
				c.Criteria[i].Met = true
			}
		}), nil},
		{"done", goldenCardIn(kanban.StatusDone, nil), nil},
		{"discarded", goldenCardIn(kanban.StatusDiscarded, nil), nil},
	}
}

// goldenNextStepAnswers runs NextStep (and Validate, which must give the same answer) for every case.
// mutate may change the service; the old revision has no card policy, so the golden run passes nil.
func goldenNextStepAnswers(t *testing.T, mutate func(*GovernanceService)) map[string]json.RawMessage {
	t.Helper()
	return goldenNextStepAnswersFor(t, mutate, nil)
}

// goldenNextStepAnswersFor is goldenNextStepAnswers with a change of each card before it is stored. A test of policy v2
// uses it to give each card what a sufficient card has, so that only the rule text of v2 differs from v1.
func goldenNextStepAnswersFor(t *testing.T, mutate func(*GovernanceService), change func(kanban.Card) kanban.Card) map[string]json.RawMessage {
	t.Helper()
	ctx := context.Background()
	out := map[string]json.RawMessage{}
	for _, c := range nextStepGoldenCases() {
		card := c.card
		if change != nil {
			card = change(card)
		}
		svc, cr, gr := newGovSvc()
		if mutate != nil {
			mutate(svc)
		}
		if err := cr.SaveCard(ctx, card); err != nil {
			t.Fatalf("%s: SaveCard: %v", c.name, err)
		}
		for _, g := range c.gates {
			gate, err := kanban.NewGate(card.ID, "grooming", g.name, "the gate "+g.name, true, nil)
			if err != nil {
				t.Fatalf("%s: NewGate: %v", c.name, err)
			}
			gate.Status = g.status
			if err := gr.SaveGate(ctx, gate); err != nil {
				t.Fatalf("%s: SaveGate: %v", c.name, err)
			}
		}
		act, err := svc.NextStep(ctx, card.ID)
		if err != nil {
			t.Fatalf("%s: NextStep: %v", c.name, err)
		}
		val, err := svc.Validate(ctx, card.ID)
		if err != nil {
			t.Fatalf("%s: Validate: %v", c.name, err)
		}
		raw, _ := json.Marshal(act)
		rawVal, _ := json.Marshal(val)
		if !bytes.Equal(raw, rawVal) {
			t.Fatalf("%s: Validate answered %s, NextStep answered %s", c.name, rawVal, raw)
		}
		out[c.name] = raw
	}
	return out
}

func goldenNextStepCheck(t *testing.T, got map[string]json.RawMessage) {
	t.Helper()
	want, err := json.MarshalIndent(got, "", "  ") // map keys are sorted: the file is stable
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	path := filepath.Join("testdata", "card_policy_v1", "next_step.json")
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	have, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden file %s is missing: %v (make it at revision 85f40f5f with -update-golden)", path, err)
	}
	if !bytes.Equal(have, want) {
		t.Fatalf("the next-step answers changed from the golden file %s\n--- golden ---\n%s\n--- now ---\n%s", path, have, want)
	}
}

// TestGovernanceNextStep_PolicyV1MatchesTheGoldenFile: a service with no card policy is a v1 service.
func TestGovernanceNextStep_PolicyV1MatchesTheGoldenFile(t *testing.T) {
	goldenNextStepCheck(t, goldenNextStepAnswers(t, nil))
}
