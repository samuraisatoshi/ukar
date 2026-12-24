// CD-SPRINT-INVARIANTS (EP-AGENT-PROFILE-HIERARCHY): Sprint.Invariants CRUD,
// mirroring the existing Sprint.DependsOn coverage.
package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func TestSprintInvariant_AddAndPersist(t *testing.T) {
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	svc := NewSprintService(sr, cr, newClock())
	ctx := context.Background()
	newTestSprint(t, sr, "SP-A")

	if err := svc.AddInvariant(ctx, "SP-A", "generalize across CPG segments"); err != nil {
		t.Fatalf("AddInvariant: %v", err)
	}
	got, _ := sr.GetSprint(ctx, "SP-A")
	if len(got.Invariants) != 1 || got.Invariants[0] != "generalize across CPG segments" {
		t.Fatalf("Invariants = %v, want [generalize across CPG segments]", got.Invariants)
	}
}

func TestSprintInvariant_AddEmpty_Rejected(t *testing.T) {
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	svc := NewSprintService(sr, cr, newClock())
	ctx := context.Background()
	newTestSprint(t, sr, "SP-A")

	if err := svc.AddInvariant(ctx, "SP-A", ""); !errors.Is(err, kanban.ErrEmptyInvariant) {
		t.Fatalf("want ErrEmptyInvariant, got %v", err)
	}
	got, _ := sr.GetSprint(ctx, "SP-A")
	if len(got.Invariants) != 0 {
		t.Error("empty invariant must not be persisted")
	}
}

func TestSprintInvariant_AddDuplicate_Idempotent(t *testing.T) {
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	svc := NewSprintService(sr, cr, newClock())
	ctx := context.Background()
	newTestSprint(t, sr, "SP-A")

	if err := svc.AddInvariant(ctx, "SP-A", "same"); err != nil {
		t.Fatalf("first add: %v", err)
	}
	if err := svc.AddInvariant(ctx, "SP-A", "same"); err != nil {
		t.Fatalf("second add should be a no-op, got: %v", err)
	}
	got, _ := sr.GetSprint(ctx, "SP-A")
	if len(got.Invariants) != 1 {
		t.Fatalf("Invariants = %v, want exactly 1 (duplicate ignored)", got.Invariants)
	}
}

func TestSprintInvariant_RemoveIdempotent(t *testing.T) {
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	svc := NewSprintService(sr, cr, newClock())
	ctx := context.Background()
	newTestSprint(t, sr, "SP-A")

	if err := svc.AddInvariant(ctx, "SP-A", "x"); err != nil {
		t.Fatalf("add: %v", err)
	}
	if err := svc.RemoveInvariant(ctx, "SP-A", "x"); err != nil {
		t.Fatalf("first removal: %v", err)
	}
	if err := svc.RemoveInvariant(ctx, "SP-A", "x"); err != nil {
		t.Fatalf("second removal should be a no-op, got: %v", err)
	}
	got, _ := sr.GetSprint(ctx, "SP-A")
	if len(got.Invariants) != 0 {
		t.Error("invariant should have been removed")
	}
}

func TestSprintInvariant_OrderPreserved(t *testing.T) {
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	svc := NewSprintService(sr, cr, newClock())
	ctx := context.Background()
	newTestSprint(t, sr, "SP-A")

	for _, inv := range []string{"first", "second", "third"} {
		if err := svc.AddInvariant(ctx, "SP-A", inv); err != nil {
			t.Fatalf("add %q: %v", inv, err)
		}
	}
	got, _ := sr.GetSprint(ctx, "SP-A")
	want := []string{"first", "second", "third"}
	if len(got.Invariants) != len(want) {
		t.Fatalf("Invariants = %v, want %v", got.Invariants, want)
	}
	for i, w := range want {
		if got.Invariants[i] != w {
			t.Errorf("position %d: got %q, want %q", i, got.Invariants[i], w)
		}
	}
}
