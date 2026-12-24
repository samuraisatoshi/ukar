package kbapp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// CD-SPRINT-VALUE-BINDING: Swap is the only path that injects a card into an
// already-active sprint (AssignSprint is blocked there by checkSprintFreeze)
// — the added card must be stamped Origin=emergent.
func TestSwap_StampsOriginEmergent(t *testing.T) {
	ctx := context.Background()
	svc, sr, cr := newSwapSvc()
	clk := newClock()

	sp, _ := kanban.NewSprint("SP-1", "S1", "deliver X", 1, clk.Now())
	sp.Status = kanban.SprintActive
	_ = sr.SaveSprint(ctx, sp)
	_ = cr.SaveCard(ctx, cardInSprint("CD-1", "SP-1", kanban.StatusBacklog))

	added := cardInSprint("CD-2", "", kanban.StatusBacklog)
	added.Origin = kanban.OriginPlanned // starts planned (e.g. from a prior sprint)
	_ = cr.SaveCard(ctx, added)

	if err := svc.Swap(ctx, "SP-1", "CD-1", "CD-2", "P0 hotfix"); err != nil {
		t.Fatalf("Swap: %v", err)
	}

	got, _ := cr.GetCard(ctx, "CD-2")
	if got.Origin != kanban.OriginEmergent {
		t.Errorf("Origin = %q, want %q", got.Origin, kanban.OriginEmergent)
	}
}

