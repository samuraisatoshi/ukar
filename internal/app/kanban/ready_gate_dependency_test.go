package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// TestMove_ReadyGate_* covers CD-CARDTASK-DEPS-ENFORCE: checkDependenciesDone
// now also runs on the grooming/backlog -> ready transition, mirroring the
// existing doing-transition coverage in TestMove_DependencyOpen.

func TestMove_ReadyGate_DependencyOpen_Blocks(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()

	// B sits open in backlog; A is groomed and depends on B.
	b := groomedReadyCard("CD-B")
	b.Status = kanban.StatusBacklog
	_ = cr.SaveCard(ctx, b)

	a := groomedReadyCard("CD-A")
	a.Status = kanban.StatusGrooming
	_ = cr.SaveCard(ctx, a)

	if err := svc.DependsOn(ctx, "CD-A", "CD-B"); err != nil {
		t.Fatalf("A->B: %v", err)
	}

	if err := svc.Move(ctx, "CD-A", kanban.StatusReady); !errors.Is(err, kanban.ErrDependencyOpen) {
		t.Errorf("want ErrDependencyOpen, got %v", err)
	}
	if cr.cards["CD-A"].Status == kanban.StatusReady {
		t.Error("card must not enter ready with an open dependency")
	}
}

func TestMove_ReadyGate_DependencyDone_Allows(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()

	b := groomedReadyCard("CD-B")
	b.Status = kanban.StatusDone
	_ = cr.SaveCard(ctx, b)

	a := groomedReadyCard("CD-A")
	a.Status = kanban.StatusGrooming
	_ = cr.SaveCard(ctx, a)

	if err := svc.DependsOn(ctx, "CD-A", "CD-B"); err != nil {
		t.Fatalf("A->B: %v", err)
	}

	if err := svc.Move(ctx, "CD-A", kanban.StatusReady); err != nil {
		t.Fatalf("groomed card with done dependency should reach ready: %v", err)
	}
	if cr.cards["CD-A"].Status != kanban.StatusReady {
		t.Errorf("card should be ready, got %s", cr.cards["CD-A"].Status)
	}
}

func TestMove_ReadyGate_NoDependency_Unaffected(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()

	a := groomedReadyCard("CD-A")
	a.Status = kanban.StatusGrooming
	_ = cr.SaveCard(ctx, a)

	if err := svc.Move(ctx, "CD-A", kanban.StatusReady); err != nil {
		t.Fatalf("card with no dependency must reach ready freely: %v", err)
	}
	if cr.cards["CD-A"].Status != kanban.StatusReady {
		t.Errorf("card should be ready, got %s", cr.cards["CD-A"].Status)
	}
}

