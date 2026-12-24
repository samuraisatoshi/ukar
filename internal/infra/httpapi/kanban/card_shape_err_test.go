package kbhttp

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// TestKanbanErr_ARefusedCardWriteIs422: the answer for a card text over a limit is 422, for the card tools and for the
// generic field and array tools (CD-GROOMING-DET-WRITE-GUARD).
func TestKanbanErr_ARefusedCardWriteIs422(t *testing.T) {
	err := &kanban.CardShapeError{Orders: []string{"Description is 1,001 characters, over the limit of 1,000: move the spec to a vault doc and link it."}}
	if got := kanbanErr(err); got != http.StatusUnprocessableEntity {
		t.Fatalf("kanbanErr = %d, want 422", got)
	}
	if got := kanbanErr(fmt.Errorf("card.Create: %w", err)); got != http.StatusUnprocessableEntity {
		t.Fatalf("kanbanErr of a wrapped error = %d, want 422", got)
	}
	if got := fieldOpsErr(err); got != http.StatusUnprocessableEntity {
		t.Fatalf("fieldOpsErr = %d, want 422", got)
	}
	if got := kanbanErr(fmt.Errorf("something else")); got != http.StatusInternalServerError {
		t.Fatalf("an unknown error = %d, want 500", got)
	}
}
