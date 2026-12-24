package kbapp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// CD-728: auto sprint-lifecycle driven by card transitions.

func cardInSprint(id, sprintID string, status kanban.CardStatus) kanban.Card {
	c, _ := kanban.NewCard(id, "", "t", "[[d]]", kanban.PriorityHigh, newClock().Now(), nil)
	c.SprintID = sprintID
	c.Status = status
	return c
}

func TestSyncOnCardDoing_ActivatesPlanningSprint(t *testing.T) {
	ctx := context.Background()
	clk := newClock()
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	sp, err := kanban.NewSprint("SP-1", "S1", "deliver X", 1, clk.Now())
	if err != nil {
		t.Fatalf("NewSprint: %v", err)
	}
	_ = sr.SaveSprint(ctx, sp)
	svc := NewSprintService(sr, cr, clk)

	if err := svc.SyncOnCardDoing(ctx, "SP-1"); err != nil {
		t.Fatalf("SyncOnCardDoing: %v", err)
	}
	got, _ := sr.GetSprint(ctx, "SP-1")
	if got.Status != kanban.SprintActive {
		t.Fatalf("status = %v, want active", got.Status)
	}
	// Idempotent: re-running on an already-active sprint is a no-op (no error).
	if err := svc.SyncOnCardDoing(ctx, "SP-1"); err != nil {
		t.Fatalf("idempotent doing: %v", err)
	}
	// Empty sprint id (card without sprint) is a no-op.
	if err := svc.SyncOnCardDoing(ctx, ""); err != nil {
		t.Fatalf("empty sprint: %v", err)
	}
}

func TestSyncOnCardDone_VelocityAndAutoClose(t *testing.T) {
	ctx := context.Background()
	clk := newClock()
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	sp, _ := kanban.NewSprint("SP-2", "S2", "deliver Y", 2, clk.Now())
	sp.Status = kanban.SprintActive
	_ = sr.SaveSprint(ctx, sp)
	_ = cr.SaveCard(ctx, cardInSprint("CD-1", "SP-2", kanban.StatusDone))
	_ = cr.SaveCard(ctx, cardInSprint("CD-2", "SP-2", kanban.StatusDoing))
	svc := NewSprintService(sr, cr, clk)

	// One of two cards done → velocity 1, sprint stays active.
	if err := svc.SyncOnCardDone(ctx, "SP-2"); err != nil {
		t.Fatalf("SyncOnCardDone: %v", err)
	}
	got, _ := sr.GetSprint(ctx, "SP-2")
	if got.VelocityActual != 1 {
		t.Fatalf("velocity = %d, want 1", got.VelocityActual)
	}
	if got.Status != kanban.SprintActive {
		t.Fatalf("status = %v, want still active (not drained)", got.Status)
	}

	// Finish the last card → all done → auto-close, velocity 2.
	_ = cr.SaveCard(ctx, cardInSprint("CD-2", "SP-2", kanban.StatusDone))
	if err := svc.SyncOnCardDone(ctx, "SP-2"); err != nil {
		t.Fatalf("SyncOnCardDone (drain): %v", err)
	}
	got, _ = sr.GetSprint(ctx, "SP-2")
	if got.Status != kanban.SprintClosed {
		t.Fatalf("status = %v, want closed (drained)", got.Status)
	}
	if got.VelocityActual != 2 {
		t.Fatalf("velocity = %d, want 2", got.VelocityActual)
	}
}

func TestSyncOnCardDone_NoOpWhenSprintNotActive(t *testing.T) {
	ctx := context.Background()
	clk := newClock()
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	sp, _ := kanban.NewSprint("SP-3", "S3", "deliver Z", 1, clk.Now()) // planning
	_ = sr.SaveSprint(ctx, sp)
	_ = cr.SaveCard(ctx, cardInSprint("CD-9", "SP-3", kanban.StatusDone))
	svc := NewSprintService(sr, cr, clk)

	if err := svc.SyncOnCardDone(ctx, "SP-3"); err != nil {
		t.Fatalf("SyncOnCardDone: %v", err)
	}
	got, _ := sr.GetSprint(ctx, "SP-3")
	if got.Status != kanban.SprintPlanning || got.VelocityActual != 0 {
		t.Fatalf("planning sprint must be untouched, got status=%v velocity=%d", got.Status, got.VelocityActual)
	}
}
