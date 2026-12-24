package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func TestSprintOrphanService_ReassignsOnlyOrphanCards(t *testing.T) {
	cards := newFakeCardRepo()
	cards.cards["CD-LIVE"] = kanban.Card{ID: "CD-LIVE", SprintID: "SP-LIVE"}
	cards.cards["CD-ORPHAN-1"] = kanban.Card{ID: "CD-ORPHAN-1", SprintID: "SP-GONE"}
	cards.cards["CD-ORPHAN-2"] = kanban.Card{ID: "CD-ORPHAN-2", SprintID: "SP-GONE", Status: kanban.StatusDone}
	cards.cards["CD-NO-SPRINT"] = kanban.Card{ID: "CD-NO-SPRINT"}
	sprints := &fakeSprintRepo{sprints: map[string]kanban.Sprint{
		"SP-LIVE": {ID: "SP-LIVE"},
		// SP-GONE intentionally absent.
	}}
	svc := NewSprintOrphanService(cards, cards, sprints, newClock())

	reassigned, err := svc.ScanAndReassign(context.Background())
	if err != nil {
		t.Fatalf("ScanAndReassign: %v", err)
	}
	want := map[string]bool{"CD-ORPHAN-1": true, "CD-ORPHAN-2": true}
	if len(reassigned) != len(want) {
		t.Fatalf("reassigned = %v, want exactly %v", reassigned, want)
	}
	for _, id := range reassigned {
		if !want[id] {
			t.Fatalf("unexpected card reassigned: %s", id)
		}
	}
	if cards.cards["CD-LIVE"].SprintID != "SP-LIVE" {
		t.Error("card with a real sprint must not be touched")
	}
	if cards.cards["CD-NO-SPRINT"].SprintID != "" {
		t.Error("card with no sprint must not be touched")
	}
	if got := cards.cards["CD-ORPHAN-1"].SprintID; got != OrphanSprintID {
		t.Errorf("CD-ORPHAN-1.SprintID = %q, want %q", got, OrphanSprintID)
	}
	if got := cards.cards["CD-ORPHAN-2"].SprintID; got != OrphanSprintID {
		t.Errorf("CD-ORPHAN-2.SprintID = %q, want %q", got, OrphanSprintID)
	}
	if _, err := sprints.GetSprint(context.Background(), OrphanSprintID); err != nil {
		t.Fatalf("sentinel sprint must be created on demand: %v", err)
	}
}

func TestSprintOrphanService_Idempotent_SecondRunReassignsNothing(t *testing.T) {
	cards := newFakeCardRepo()
	cards.cards["CD-ORPHAN"] = kanban.Card{ID: "CD-ORPHAN", SprintID: "SP-GONE"}
	sprints := &fakeSprintRepo{sprints: map[string]kanban.Sprint{}}
	svc := NewSprintOrphanService(cards, cards, sprints, newClock())

	if _, err := svc.ScanAndReassign(context.Background()); err != nil {
		t.Fatalf("first scan: %v", err)
	}
	reassigned, err := svc.ScanAndReassign(context.Background())
	if err != nil {
		t.Fatalf("second scan: %v", err)
	}
	if len(reassigned) != 0 {
		t.Fatalf("second run reassigned %v, want none (idempotent)", reassigned)
	}
}

func TestSprintOrphanService_RealSprintLookupError_Propagates(t *testing.T) {
	cards := newFakeCardRepo()
	cards.cards["CD-X"] = kanban.Card{ID: "CD-X", SprintID: "SP-X"}
	sprints := &fakeFailingSprintRepo{err: errors.New("connection refused")}
	svc := NewSprintOrphanService(cards, cards, sprints, newClock())

	if _, err := svc.ScanAndReassign(context.Background()); err == nil {
		t.Fatal("ScanAndReassign must propagate a real infra error, not silently skip it")
	}
}
