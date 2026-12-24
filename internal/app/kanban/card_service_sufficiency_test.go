package kbapp

// CD-GROOMING-DET-CARD-SUFFICIENCY, task T02: under card policy v2 a card leaves grooming for ready only when it is
// sufficient. Under v1 the move is as before. A card that is already in ready, doing or done is not blocked.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// storeGrooming stores a sufficient card in grooming and lets the test change it before the store.
func storeGrooming(t *testing.T, cr *fakeCardRepo, id string, change func(*kanban.Card)) {
	t.Helper()
	c := kanban.Card{
		ID: id, Title: "A card that says what it is about", Description: strings.Repeat("d", 40),
		ScopeDoc: "12-Scope-Docs/x.md", Status: kanban.StatusGrooming, Priority: kanban.PriorityHigh,
		Criteria: crit("first criterion", "second criterion"),
	}
	if change != nil {
		change(&c)
	}
	if err := cr.SaveCard(context.Background(), c); err != nil {
		t.Fatal(err)
	}
}

func statusOf(cr *fakeCardRepo, id string) kanban.CardStatus { return cr.cards[id].Status }

func TestSufficiency_MoveToReadyUnderV2RefusesEachMissingItemAndTheCardStays(t *testing.T) {
	cases := []struct {
		name   string
		change func(*kanban.Card)
		prefix string
	}{
		{"no title", func(c *kanban.Card) { c.Title = "" }, "The card has no title"},
		{"a short description", func(c *kanban.Card) { c.Description = strings.Repeat("d", 39) }, "The description is too short (39 of 40"},
		{"no ref", func(c *kanban.Card) { c.ScopeDoc = "" }, "The card has no ref to the vault doc"},
		{"a ref that is not an md path", func(c *kanban.Card) { c.ScopeDoc = "12-Scope-Docs/x" }, "The card has no ref to the vault doc"},
		{"one criterion", func(c *kanban.Card) { c.Criteria = c.Criteria[:1] }, "The criteria list is too short (1 of 2)"},
		{"criteria as plain text", func(c *kanban.Card) { c.Description = strings.Repeat("d", 40) + "\nAcceptance criteria:\n- one" }, "The description holds acceptance criteria as plain text"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			svc, cr := guarded(policyOn)
			storeGrooming(t, cr, "CD-1", tc.change)
			err := svc.Move(context.Background(), "CD-1", kanban.StatusReady)
			if !errors.Is(err, kanban.ErrCardInsufficient) {
				t.Fatalf("error = %v, want ErrCardInsufficient", err)
			}
			var se *kanban.CardSufficiencyError
			if !errors.As(err, &se) || len(se.Orders) == 0 || !strings.HasPrefix(se.Orders[0], tc.prefix) {
				t.Fatalf("orders = %+v, want the first to start with %q", se, tc.prefix)
			}
			if got := statusOf(cr, "CD-1"); got != kanban.StatusGrooming {
				t.Fatalf("a refused move changed the status to %s", got)
			}
		})
	}
}

func TestSufficiency_ASufficientCardMovesToReadyUnderV2(t *testing.T) {
	svc, cr := guarded(policyOn)
	storeGrooming(t, cr, "CD-1", nil)
	if err := svc.Move(context.Background(), "CD-1", kanban.StatusReady); err != nil {
		t.Fatalf("a sufficient card was refused: %v", err)
	}
	if got := statusOf(cr, "CD-1"); got != kanban.StatusReady {
		t.Fatalf("status = %s, want ready", got)
	}
}

// Under v1 the move is as before: the card of the old format, with a description of 280 characters and no ref, moves.
func TestSufficiency_UnderV1TheOldFormatMovesToReadyUkarefore(t *testing.T) {
	for name, on := range map[string]func(context.Context) bool{"no check at all": nil, "a check that says v1": policyOff} {
		on := on
		t.Run(name, func(t *testing.T) {
			svc, cr := guarded(on)
			storeGrooming(t, cr, "CD-OLD", func(c *kanban.Card) { c.ScopeDoc = ""; c.Description = strings.Repeat("a", 280) })
			storeGrooming(t, cr, "CD-BARE", func(c *kanban.Card) { c.ScopeDoc = ""; c.Description = "short"; c.Criteria = nil })
			for _, id := range []string{"CD-OLD", "CD-BARE"} {
				if err := svc.Move(context.Background(), id, kanban.StatusReady); err != nil {
					t.Fatalf("%s: v1 refused the move: %v", id, err)
				}
			}
		})
	}
}

// A card that is already in ready, doing or done is not blocked by the rule, and neither is a card that enters ready from
// another status than grooming.
func TestSufficiency_CardsInFlightAreNotBlockedUnderV2(t *testing.T) {
	ctx := context.Background()
	svc, cr := guarded(policyOn)

	// A card in ready from before the switch, of the old format, moves on to doing.
	storeGrooming(t, cr, "CD-READY", func(c *kanban.Card) {
		c.ScopeDoc = ""
		c.Description = strings.Repeat("a", 280)
		c.Status = kanban.StatusReady
		c.SprintID, c.Agent = "SP-1", "agent"
	})
	if err := svc.Move(ctx, "CD-READY", kanban.StatusDoing); err != nil {
		t.Fatalf("a card in ready of the old format was refused its move to doing: %v", err)
	}

	// A card that comes back from blocked to ready, with no ref, is not checked: it did not leave grooming now.
	storeGrooming(t, cr, "CD-BLOCKED", func(c *kanban.Card) { c.ScopeDoc = ""; c.Status = kanban.StatusBlocked })
	if err := svc.Move(ctx, "CD-BLOCKED", kanban.StatusReady); err != nil {
		t.Fatalf("a blocked card was refused its move to ready: %v", err)
	}

	// A card in grooming that goes back to backlog is not checked either.
	storeGrooming(t, cr, "CD-BACK", func(c *kanban.Card) { c.ScopeDoc = "" })
	if err := svc.Move(ctx, "CD-BACK", kanban.StatusBacklog); err != nil {
		t.Fatalf("a card going back to backlog was refused: %v", err)
	}
}

func TestSufficiency_ThePolicyIsReadOnlyForTheMoveFromGroomingToReady(t *testing.T) {
	ctx := context.Background()
	calls := 0
	svc, cr := guarded(func(context.Context) bool { calls++; return true })
	storeGrooming(t, cr, "CD-1", nil)
	storeGrooming(t, cr, "CD-2", nil)
	if err := svc.Move(ctx, "CD-1", kanban.StatusBacklog); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("the policy was read %d times for a move to backlog, want 0", calls)
	}
	// A card that comes back from blocked to ready did not leave grooming: the policy is not read for it either.
	storeGrooming(t, cr, "CD-3", func(c *kanban.Card) { c.Status = kanban.StatusBlocked })
	if err := svc.Move(ctx, "CD-3", kanban.StatusReady); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("the policy was read %d times for a move from blocked to ready, want 0", calls)
	}
	if err := svc.Move(ctx, "CD-2", kanban.StatusReady); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("the policy was read %d times for the move from grooming to ready, want 1", calls)
	}
}

func TestSufficiency_ThePolicyChangeAppliesAtOnce(t *testing.T) {
	ctx := context.Background()
	v2 := true
	svc, cr := guarded(func(context.Context) bool { return v2 })
	for i, want := range []bool{true, false, true, false} { // refused or moved, for a card with no ref
		v2 = want
		id := "CD-" + string(rune('A'+i))
		storeGrooming(t, cr, id, func(c *kanban.Card) { c.ScopeDoc = "" })
		err := svc.Move(ctx, id, kanban.StatusReady)
		if (err != nil) != want {
			t.Fatalf("call %d with v2=%v: error = %v", i, want, err)
		}
	}
}

// --- next-step ---------------------------------------------------------------------------------------------------------

func storeForNextStep(t *testing.T, cr *fakeCardRepo, id string, change func(*kanban.Card)) {
	t.Helper()
	storeGrooming(t, cr, id, change)
}

func TestSufficiency_NextStepUnderV2NamesTheMissingItemsOfACardInGrooming(t *testing.T) {
	ctx := context.Background()
	svc, cr, _ := newGovSvc()
	svc.WithCardPolicyV2(policyV2)
	storeForNextStep(t, cr, "CD-1", func(c *kanban.Card) { c.ScopeDoc = ""; c.Criteria = nil })

	act, err := svc.NextStep(ctx, "CD-1")
	if err != nil {
		t.Fatal(err)
	}
	if act.Intent != "groom" || !act.Blocked || act.ToStatus != kanban.StatusGrooming {
		t.Fatalf("action = %+v, want a blocked groom step", act)
	}
	for _, want := range []string{
		"Make the card sufficient before readying.",
		"The card has no ref to the vault doc: link a path that ends in .md with kanban_card-scope-doc.",
		"The criteria list is too short (0 of 2): add them with kanban_card-criteria-add.",
		kanban.CardShapeRule(),
	} {
		if !strings.Contains(act.Description, want) {
			t.Errorf("the description does not hold %q: %q", want, act.Description)
		}
	}
	if strings.Contains(act.Description, "The card has no title") {
		t.Errorf("the description names an item that is not missing: %q", act.Description)
	}
}

func TestSufficiency_NextStepUnderV2OfASufficientCardIsTheUsualStepWithTheRule(t *testing.T) {
	ctx := context.Background()
	v1svc, v1cr, _ := newGovSvc()
	v1svc.WithCardPolicyV2(policyV1)
	v2svc, v2cr, _ := newGovSvc()
	v2svc.WithCardPolicyV2(policyV2)
	storeForNextStep(t, v1cr, "CD-1", nil)
	storeForNextStep(t, v2cr, "CD-1", nil)
	a1, err := v1svc.NextStep(ctx, "CD-1")
	if err != nil {
		t.Fatal(err)
	}
	a2, err := v2svc.NextStep(ctx, "CD-1")
	if err != nil {
		t.Fatal(err)
	}
	if a2.Description != a1.Description+" "+kanban.CardShapeRule() || a2.Intent != a1.Intent || a2.Blocked != a1.Blocked {
		t.Fatalf("v1 %+v, v2 %+v: a sufficient card must get the usual step plus the rule", a1, a2)
	}
}

func TestSufficiency_NextStepUnderV1IsThePreviousAnswerForACardThatIsNotSufficient(t *testing.T) {
	ctx := context.Background()
	for name, on := range map[string]func(context.Context) bool{"no check at all": nil, "a check that says v1": policyV1} {
		on := on
		t.Run(name, func(t *testing.T) {
			svc, cr, _ := newGovSvc()
			if on != nil {
				svc.WithCardPolicyV2(on)
			}
			storeForNextStep(t, cr, "CD-1", func(c *kanban.Card) { c.ScopeDoc = ""; c.Criteria = nil })
			act, err := svc.NextStep(ctx, "CD-1")
			if err != nil {
				t.Fatal(err)
			}
			if want := "Link a scope doc and add at least 2 acceptance criteria before readying."; act.Description != want || !act.Blocked {
				t.Fatalf("action = %+v, want the previous blocked step %q", act, want)
			}
		})
	}
}

func TestSufficiency_NextStepReadsThePolicyOnlyForACardInGrooming(t *testing.T) {
	ctx := context.Background()
	calls := 0
	svc, cr, _ := newGovSvc()
	svc.WithCardPolicyV2(func(context.Context) bool { calls++; return true })
	storeForNextStep(t, cr, "CD-DOING", func(c *kanban.Card) { c.Status = kanban.StatusDoing })
	if _, err := svc.NextStep(ctx, "CD-DOING"); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("the policy was read %d times for a doing card, want 0", calls)
	}
}
