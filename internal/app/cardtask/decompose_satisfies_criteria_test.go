// Tests for CD-SPRINT-VALUE-BINDING: cardtask_decompose binds every CardTask
// to an index into its parent Card's acceptance criteria.
package cardtask

import (
	"context"
	"errors"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

func TestDecompose_AutoDerivedUnits_SetSatisfiesCriteriaByIndex(t *testing.T) {
	cards := fakeCards{summary: CardSummary{
		ID:    "CD-9002",
		Title: "Auto derive",
		AcceptanceCriteria: []string{
			"Given X, when Y, then Z one",
			"Given X, when Y, then Z two",
		},
	}}
	svc := NewDecomposeService(cards, &fakeRepo{})
	tasks, err := svc.Decompose(context.Background(), DecomposeRequest{CardID: "CD-9002"})
	if err != nil {
		t.Fatalf("Decompose: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(tasks))
	}
	for i, task := range tasks {
		if got := task.Contract.SatisfiesCriteria; len(got) != 1 || got[0] != i {
			t.Errorf("task %d SatisfiesCriteria = %v, want [%d]", i, got, i)
		}
	}
}

// TestDecompose_CallerUnit_OmittedSatisfiesCriteria_Allowed: an unset binding
// is NOT rejected — requiring it unconditionally would break every existing
// decompose caller today (the MCP tool surface doesn't expose
// satisfies_criteria yet). Only a DECLARED-but-invalid index is rejected
// (see TestDecompose_CallerUnit_InvalidIndex_Rejected).
func TestDecompose_CallerUnit_OmittedSatisfiesCriteria_Allowed(t *testing.T) {
	cards := fakeCards{summary: CardSummary{
		ID:                 "CD-9003",
		Title:              "Missing binding",
		AcceptanceCriteria: []string{"ac one"},
	}}
	svc := NewDecomposeService(cards, &fakeRepo{})
	_, err := svc.Decompose(context.Background(), DecomposeRequest{
		CardID: "CD-9003",
		Units:  []UnitHint{{Type: domain.UnitClass, Name: "pkg.Thing"}},
	})
	if err != nil {
		t.Fatalf("omitted SatisfiesCriteria must not be rejected, got err: %v", err)
	}
}

func TestDecompose_CallerUnit_InvalidIndex_Rejected(t *testing.T) {
	cards := fakeCards{summary: CardSummary{
		ID:                 "CD-9004",
		Title:              "Out of range",
		AcceptanceCriteria: []string{"ac one"},
	}}
	svc := NewDecomposeService(cards, &fakeRepo{})
	_, err := svc.Decompose(context.Background(), DecomposeRequest{
		CardID: "CD-9004",
		Units:  []UnitHint{{Type: domain.UnitClass, Name: "pkg.Thing", SatisfiesCriteria: []int{5}}},
	})
	if !errors.Is(err, domain.ErrMissingSatisfiesCriteria) {
		t.Fatalf("want ErrMissingSatisfiesCriteria for out-of-range index, got %v", err)
	}
}

func TestDecompose_CallerUnit_ValidIndex_Accepted(t *testing.T) {
	cards := fakeCards{summary: CardSummary{
		ID:                 "CD-9005",
		Title:              "Valid binding",
		AcceptanceCriteria: []string{"ac one", "ac two"},
	}}
	svc := NewDecomposeService(cards, &fakeRepo{})
	tasks, err := svc.Decompose(context.Background(), DecomposeRequest{
		CardID: "CD-9005",
		Units:  []UnitHint{{Type: domain.UnitClass, Name: "pkg.Thing", SatisfiesCriteria: []int{1}}},
	})
	if err != nil {
		t.Fatalf("Decompose: %v", err)
	}
	if got := tasks[0].Contract.SatisfiesCriteria; len(got) != 1 || got[0] != 1 {
		t.Errorf("SatisfiesCriteria = %v, want [1]", got)
	}
}

// TestDecompose_RequireSatisfiesCriteria_OmittedRejected: CD-KANBAN-CREATION-GATE
// — when CardSummary.RequireSatisfiesCriteria is set (emergent card in a
// locked sprint, per the adapter), an omitted binding is now rejected instead
// of silently allowed.
func TestDecompose_RequireSatisfiesCriteria_OmittedRejected(t *testing.T) {
	cards := fakeCards{summary: CardSummary{
		ID:                       "CD-9007",
		Title:                    "Locked emergent",
		AcceptanceCriteria:       []string{"ac one"},
		RequireSatisfiesCriteria: true,
	}}
	svc := NewDecomposeService(cards, &fakeRepo{})
	_, err := svc.Decompose(context.Background(), DecomposeRequest{
		CardID: "CD-9007",
		Units:  []UnitHint{{Type: domain.UnitClass, Name: "pkg.Thing"}},
	})
	if !errors.Is(err, domain.ErrMissingSatisfiesCriteria) {
		t.Fatalf("want ErrMissingSatisfiesCriteria when required and omitted, got %v", err)
	}
}

// TestDecompose_RequireSatisfiesCriteria_ValidIndexAccepted: the gate only
// rejects an omitted/invalid binding — a valid one is accepted as usual.
func TestDecompose_RequireSatisfiesCriteria_ValidIndexAccepted(t *testing.T) {
	cards := fakeCards{summary: CardSummary{
		ID:                       "CD-9008",
		Title:                    "Locked emergent, valid binding",
		AcceptanceCriteria:       []string{"ac one"},
		RequireSatisfiesCriteria: true,
	}}
	svc := NewDecomposeService(cards, &fakeRepo{})
	tasks, err := svc.Decompose(context.Background(), DecomposeRequest{
		CardID: "CD-9008",
		Units:  []UnitHint{{Type: domain.UnitClass, Name: "pkg.Thing", SatisfiesCriteria: []int{0}}},
	})
	if err != nil {
		t.Fatalf("Decompose: %v", err)
	}
	if got := tasks[0].Contract.SatisfiesCriteria; len(got) != 1 || got[0] != 0 {
		t.Errorf("SatisfiesCriteria = %v, want [0]", got)
	}
}

func TestDecompose_NoAcceptanceCriteria_SatisfiesCriteriaNotRequired(t *testing.T) {
	// Mirrors checkReviewGate's convention: a card with zero criteria is exempt.
	cards := fakeCards{summary: CardSummary{ID: "CD-9006", Title: "No AC"}}
	svc := NewDecomposeService(cards, &fakeRepo{})
	_, err := svc.Decompose(context.Background(), DecomposeRequest{
		CardID: "CD-9006",
		Units:  []UnitHint{{Type: domain.UnitClass, Name: "pkg.Thing"}},
	})
	if err != nil {
		t.Fatalf("card with no AC must not require SatisfiesCriteria, got err: %v", err)
	}
}

