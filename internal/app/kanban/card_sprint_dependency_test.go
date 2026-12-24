package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// CD-SPRINT-VALUE-BINDING: implicit dependency-by-value-delivery — a card with
// no explicit Card.DependsOn is gated by its sprint's Sprint.DependsOn chain.

func TestMove_ImplicitSprintDependency_Blocks(t *testing.T) {
	svc, cr, _, sr := newCardSvcWithOwnership()
	ctx := context.Background()

	predecessor, _ := kanban.NewSprint("SP-A", "A", "goal A", 0, newClock().Now())
	_ = sr.SaveSprint(ctx, predecessor)
	successor, _ := kanban.NewSprint("SP-B", "B", "goal B", 0, newClock().Now())
	successor.DependsOn = []string{"SP-A"}
	_ = sr.SaveSprint(ctx, successor)

	a := groomedReadyCard("CD-A")
	a.Status = kanban.StatusGrooming
	a.SprintID = "SP-B"
	a.DependsOn = nil // no explicit dependency — implicit sprint gate must apply
	_ = cr.SaveCard(ctx, a)

	if err := svc.Move(ctx, "CD-A", kanban.StatusReady); !errors.Is(err, kanban.ErrSprintDependencyOpen) {
		t.Errorf("want ErrSprintDependencyOpen, got %v", err)
	}
	if cr.cards["CD-A"].Status == kanban.StatusReady {
		t.Error("card must not enter ready while its sprint's dependency is open")
	}
}

func TestMove_ImplicitSprintDependency_ReleasesOnClose(t *testing.T) {
	svc, cr, _, sr := newCardSvcWithOwnership()
	ctx := context.Background()

	predecessor, _ := kanban.NewSprint("SP-A", "A", "goal A", 0, newClock().Now())
	predecessor.Status = kanban.SprintClosed
	_ = sr.SaveSprint(ctx, predecessor)
	successor, _ := kanban.NewSprint("SP-B", "B", "goal B", 0, newClock().Now())
	successor.DependsOn = []string{"SP-A"}
	_ = sr.SaveSprint(ctx, successor)

	a := groomedReadyCard("CD-A")
	a.Status = kanban.StatusGrooming
	a.SprintID = "SP-B"
	a.DependsOn = nil
	_ = cr.SaveCard(ctx, a)

	if err := svc.Move(ctx, "CD-A", kanban.StatusReady); err != nil {
		t.Fatalf("predecessor closed, ready should succeed: %v", err)
	}
	if cr.cards["CD-A"].Status != kanban.StatusReady {
		t.Errorf("card should be ready, got %s", cr.cards["CD-A"].Status)
	}
}

func TestMove_ImplicitSprintDependency_ExplicitCardDependencyWins(t *testing.T) {
	svc, cr, _, sr := newCardSvcWithOwnership()
	ctx := context.Background()

	// Sprint dependency is OPEN, but the card declares its own explicit
	// DependsOn (already done) — explicit wins, implicit check is skipped.
	predecessor, _ := kanban.NewSprint("SP-A", "A", "goal A", 0, newClock().Now())
	_ = sr.SaveSprint(ctx, predecessor)
	successor, _ := kanban.NewSprint("SP-B", "B", "goal B", 0, newClock().Now())
	successor.DependsOn = []string{"SP-A"}
	_ = sr.SaveSprint(ctx, successor)

	dep := groomedReadyCard("CD-DEP")
	dep.Status = kanban.StatusDone
	_ = cr.SaveCard(ctx, dep)

	a := groomedReadyCard("CD-A")
	a.Status = kanban.StatusGrooming
	a.SprintID = "SP-B"
	a.DependsOn = []string{"CD-DEP"}
	_ = cr.SaveCard(ctx, a)

	if err := svc.Move(ctx, "CD-A", kanban.StatusReady); err != nil {
		t.Fatalf("explicit dependency satisfied, should succeed despite open sprint dependency: %v", err)
	}
}

func TestMove_ImplicitSprintDependency_NilSprintsPort_NoOp(t *testing.T) {
	// newCardSvc (no Sprints port wired) must not error just because the port
	// is absent — zero-blast-radius for callers that never wire Sprints.
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()

	a := groomedReadyCard("CD-A")
	a.Status = kanban.StatusGrooming
	a.SprintID = "SP-1"
	a.DependsOn = nil
	_ = cr.SaveCard(ctx, a)

	if err := svc.Move(ctx, "CD-A", kanban.StatusReady); err != nil {
		t.Fatalf("nil Sprints port must be a no-op, got: %v", err)
	}
}

