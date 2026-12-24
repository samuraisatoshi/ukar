// Tests for CD-CARDTASK-ATOMIC-CONTRACT: deriveUnitsFromAC must sanitize
// unit names it derives from free-form AC text so its own heuristic output
// never trips the unit_name atomicity guard added to NewTaskContract.
package cardtask

import (
	"context"
	"testing"
)

func TestSanitizeUnitName_StripsGluedEdgePunctuation(t *testing.T) {
	tests := []struct{ in, want string }{
		{"profile,", "profile"},
		{"sync;", "sync"},
		{"domain.cardtask.Unit", "domain.cardtask.Unit"},
		{"internal/domain/cardtask.Unit,", "internal/domain/cardtask.Unit"},
		{",;+&", ""},
	}
	for _, tt := range tests {
		if got := sanitizeUnitName(tt.in); got != tt.want {
			t.Errorf("sanitizeUnitName(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestDecompose_DerivedUnitNameWithGluedPunctuation_DoesNotSelfBreak(t *testing.T) {
	cards := fakeCards{summary: CardSummary{
		ID:    "CD-9001",
		Title: "Atomic sanitize",
		AcceptanceCriteria: []string{
			"Given a request, when created, then it must update the user profile,",
		},
	}}
	svc := NewDecomposeService(cards, &fakeRepo{})
	tasks, err := svc.Decompose(context.Background(), DecomposeRequest{CardID: "CD-9001"})
	if err != nil {
		t.Fatalf("decompose must not fail on its own derived unit name, got err: %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(tasks))
	}
	if got := tasks[0].Contract.Unit.Name; got != "profile" {
		t.Fatalf("derived unit name must be sanitized to %q, got %q", "profile", got)
	}
}
