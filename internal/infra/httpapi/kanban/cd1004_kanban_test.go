package kbhttp

// cd1004_kanban_test.go — CD-1004: kanbanErr mapper coverage for review-gate/scope-doc stale errors.

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func TestKanbanErr_ReviewGateStale_Returns422(t *testing.T) {
	got := kanbanErr(fmt.Errorf("wrap: %w", kanban.ErrReviewGateStale))
	if got != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d", got)
	}
}

func TestKanbanErr_ScopeDocStale_Returns422(t *testing.T) {
	got := kanbanErr(fmt.Errorf("wrap: %w", kanban.ErrScopeDocStale))
	if got != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d", got)
	}
}
