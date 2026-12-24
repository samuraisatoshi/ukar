package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func newSwapSvc() (*SprintService, *fakeSprintRepo, *fakeCardRepo) {
	clk := newClock()
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	svc := NewSprintService(sr, cr, clk, SprintSwapPorts{CardReader: cr, CardWriter: cr})
	return svc, sr, cr
}

func TestSwap_CardNotInSprint_Returns422(t *testing.T) {
	ctx := context.Background()
	svc, sr, cr := newSwapSvc()
	clk := newClock()

	sp, _ := kanban.NewSprint("SP-1", "S1", "deliver X", 1, clk.Now())
	sp.Status = kanban.SprintActive
	_ = sr.SaveSprint(ctx, sp)
	// CD-1 belongs to a DIFFERENT sprint than the one named in Swap.
	_ = cr.SaveCard(ctx, cardInSprint("CD-1", "SP-OTHER", kanban.StatusBacklog))
	_ = cr.SaveCard(ctx, cardInSprint("CD-2", "", kanban.StatusBacklog))

	err := svc.Swap(ctx, "SP-1", "CD-1", "CD-2", "testing")
	if !errors.Is(err, kanban.ErrCardNotInSprint) {
		t.Fatalf("want ErrCardNotInSprint, got %v", err)
	}
}

func TestSwap_HappyPath(t *testing.T) {
	ctx := context.Background()
	svc, sr, cr := newSwapSvc()
	clk := newClock()

	sp, _ := kanban.NewSprint("SP-1", "S1", "deliver X", 1, clk.Now())
	sp.Status = kanban.SprintActive
	_ = sr.SaveSprint(ctx, sp)
	_ = cr.SaveCard(ctx, cardInSprint("CD-1", "SP-1", kanban.StatusBacklog))
	_ = cr.SaveCard(ctx, cardInSprint("CD-2", "", kanban.StatusBacklog))

	if err := svc.Swap(ctx, "SP-1", "CD-1", "CD-2", "testing"); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	removed, _ := cr.GetCard(ctx, "CD-1")
	if removed.SprintID != "" {
		t.Errorf("removed card sprint_id = %q, want empty", removed.SprintID)
	}
	added, _ := cr.GetCard(ctx, "CD-2")
	if added.SprintID != "SP-1" {
		t.Errorf("added card sprint_id = %q, want SP-1", added.SprintID)
	}
}

func TestSwap_SprintNotActive_ReturnsInvalidTransition(t *testing.T) {
	ctx := context.Background()
	svc, sr, cr := newSwapSvc()
	clk := newClock()

	sp, _ := kanban.NewSprint("SP-1", "S1", "deliver X", 1, clk.Now())
	_ = sr.SaveSprint(ctx, sp) // planning, not active
	_ = cr.SaveCard(ctx, cardInSprint("CD-1", "SP-1", kanban.StatusBacklog))
	_ = cr.SaveCard(ctx, cardInSprint("CD-2", "", kanban.StatusBacklog))

	err := svc.Swap(ctx, "SP-1", "CD-1", "CD-2", "testing")
	if !errors.Is(err, kanban.ErrInvalidTransition) {
		t.Fatalf("want ErrInvalidTransition, got %v", err)
	}
}
