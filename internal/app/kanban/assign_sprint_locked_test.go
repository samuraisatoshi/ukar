// Test for CD-KANBAN-CREATION-GATE: kanban_card-assign-sprint against a
// locked (active) sprint must never silently succeed as "planned" — it is
// rejected outright by the pre-existing checkSprintFreeze guard. Swap is the
// only sanctioned path into an active sprint, and it already stamps
// Origin=emergent (CD-SPRINT-VALUE-BINDING T02, see sprint_swap_origin_test.go).
package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func TestAssignSprint_ActiveSprint_RejectedNotSilentPlanned(t *testing.T) {
	svc, cr, _, sr := newCardSvcWithOwnership()
	ctx := context.Background()
	seed(cr, "CD-1", kanban.StatusBacklog)
	sr.sprints["SP-1"] = kanban.Sprint{ID: "SP-1", Status: kanban.SprintActive}

	err := svc.AssignSprint(ctx, "CD-1", "SP-1")
	if !errors.Is(err, kanban.ErrSprintFrozen) {
		t.Fatalf("want ErrSprintFrozen assigning into an active sprint, got %v", err)
	}

	c, _ := cr.GetCard(ctx, "CD-1")
	if c.SprintID == "SP-1" {
		t.Fatalf("card must not be silently assigned into the active sprint")
	}
}

func TestAssignSprint_PlanningSprint_Allowed(t *testing.T) {
	svc, cr, _, sr := newCardSvcWithOwnership()
	ctx := context.Background()
	seed(cr, "CD-1", kanban.StatusBacklog)
	sr.sprints["SP-1"] = kanban.Sprint{ID: "SP-1"}

	if err := svc.AssignSprint(ctx, "CD-1", "SP-1"); err != nil {
		t.Fatalf("assign into a planning (non-active) sprint must be allowed: %v", err)
	}
	c, _ := cr.GetCard(ctx, "CD-1")
	if c.SprintID != "SP-1" {
		t.Fatalf("card.SprintID = %q, want SP-1", c.SprintID)
	}
}
