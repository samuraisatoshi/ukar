package kbapp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeKanbanOntology struct {
	epics []string
	cards []string
	rules []string
}

func (f *fakeKanbanOntology) EmitEpicOntology(_ context.Context, ws, epicID, _, _, status string, _ EpicOntologyHints) {
	f.epics = append(f.epics, ws+":"+epicID+":"+status)
}
func (f *fakeKanbanOntology) EmitCardOntology(_ context.Context, ws string, c kanban.Card) {
	f.cards = append(f.cards, ws+":"+c.ID+":"+string(c.Status))
}
func (f *fakeKanbanOntology) EmitCriterionRule(_ context.Context, ws, cardID, ruleID string) {
	f.rules = append(f.rules, ws+":"+cardID+":"+ruleID)
}

func TestEpicService_EmitsOntologyOnLifecycle(t *testing.T) {
	epics := newFakeEpicRepo()
	onto := &fakeKanbanOntology{}
	svc := NewEpicService(epics, newClock()).WithOntology("ws-1", onto)

	ctx := context.Background()
	if _, err := svc.Create(ctx, "EP-1", "Epic 1", "Scope", kanban.PriorityHigh); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := svc.Update(ctx, "EP-1", "Epic 1b", "Updated", kanban.PriorityCritical); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := svc.Start(ctx, "EP-1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := svc.Complete(ctx, "EP-1"); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if err := svc.Approve(ctx, "EP-1", true); err != nil {
		t.Fatalf("approve: %v", err)
	}

	if len(onto.epics) != 4 {
		t.Fatalf("expected 4 epic emissions (create, update, complete, approve), got %v", onto.epics)
	}
}
