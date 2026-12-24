package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// CD-SPRINT-VALUE-BINDING: Sprint.DependsOn cycle detection, mirroring the
// existing Card.DependsOn coverage (TestDependsOn_SelfLoop/TestDependsOn_Cycle
// in card_service_test.go).

func newTestSprint(t *testing.T, sr *fakeSprintRepo, id string) {
	t.Helper()
	sp, err := kanban.NewSprint(id, id, "goal", 0, newClock().Now())
	if err != nil {
		t.Fatalf("NewSprint %s: %v", id, err)
	}
	if err := sr.SaveSprint(context.Background(), sp); err != nil {
		t.Fatalf("SaveSprint %s: %v", id, err)
	}
}

func TestSprintDependsOn_SelfLoop(t *testing.T) {
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	svc := NewSprintService(sr, cr, newClock())
	ctx := context.Background()
	newTestSprint(t, sr, "SP-A")

	if err := svc.DependsOn(ctx, "SP-A", "SP-A"); !errors.Is(err, kanban.ErrSprintSelfDependency) {
		t.Errorf("want ErrSprintSelfDependency, got %v", err)
	}
	got, _ := sr.GetSprint(ctx, "SP-A")
	if len(got.DependsOn) != 0 {
		t.Error("self-dependency must not be persisted")
	}
}

func TestSprintDependsOn_Cycle(t *testing.T) {
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	svc := NewSprintService(sr, cr, newClock())
	ctx := context.Background()
	newTestSprint(t, sr, "SP-A")
	newTestSprint(t, sr, "SP-B")

	// A depends on B is fine.
	if err := svc.DependsOn(ctx, "SP-A", "SP-B"); err != nil {
		t.Fatalf("A->B should succeed: %v", err)
	}
	// B depends on A would close the cycle A->B->A.
	if err := svc.DependsOn(ctx, "SP-B", "SP-A"); !errors.Is(err, kanban.ErrSprintDependencyCycle) {
		t.Errorf("want ErrSprintDependencyCycle, got %v", err)
	}
	got, _ := sr.GetSprint(ctx, "SP-B")
	if len(got.DependsOn) != 0 {
		t.Error("cyclic dependency must not be persisted")
	}
}

func TestSprintDependsOn_RemoveDependency_Idempotent(t *testing.T) {
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	svc := NewSprintService(sr, cr, newClock())
	ctx := context.Background()
	newTestSprint(t, sr, "SP-A")
	newTestSprint(t, sr, "SP-B")

	if err := svc.DependsOn(ctx, "SP-A", "SP-B"); err != nil {
		t.Fatalf("A->B: %v", err)
	}
	if err := svc.RemoveDependency(ctx, "SP-A", "SP-B"); err != nil {
		t.Fatalf("first removal: %v", err)
	}
	if err := svc.RemoveDependency(ctx, "SP-A", "SP-B"); err != nil {
		t.Fatalf("second removal should be a no-op, got: %v", err)
	}
	got, _ := sr.GetSprint(ctx, "SP-A")
	if len(got.DependsOn) != 0 {
		t.Error("dependency should have been removed")
	}
}

