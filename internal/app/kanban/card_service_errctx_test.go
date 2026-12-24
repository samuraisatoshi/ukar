package kbapp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// TestAssignSprint_notFound_hasContext proves CD-ORCHOPS-A2: a missing/cross-workspace
// sprint yields an error that names the sprint id and workspace, while still being an
// ErrNotFound (so the HTTP layer maps 404) — no more opaque "not found" (fixes CD-2008).
func TestAssignSprint_notFound_hasContext(t *testing.T) {
	cr := newFakeCardRepo()
	svc := NewCardService(CardPorts{
		Reader: cr, Writer: cr, Criteria: cr, Links: cr,
		Sprints: newFakeSprintRepo(), // empty → GetSprint returns ErrNotFound
	}, newClock(), "BACK-END")

	err := svc.AssignSprint(context.Background(), "CD-1", "SP-MISSING")
	if err == nil {
		t.Fatal("expected error for missing sprint")
	}
	if !errors.Is(err, kanban.ErrNotFound) {
		t.Errorf("must preserve ErrNotFound for the 404 mapping, got %v", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "SP-MISSING") || !strings.Contains(msg, "BACK-END") {
		t.Errorf("error must name the sprint and workspace, got %q", msg)
	}
}

// TestCheckDependenciesDone_dangling_hasContext proves CD-ORCHOPS-A2: a dangling
// dependency (deleted or reassigned) yields an error that names the dependency id,
// still ErrNotFound-typed — the doing-transition 404 becomes self-diagnosable.
func TestCheckDependenciesDone_dangling_hasContext(t *testing.T) {
	cr := newFakeCardRepo() // empty → GetCard(dep) returns ErrNotFound
	svc := NewCardService(CardPorts{
		Reader: cr, Writer: cr, Criteria: cr, Links: cr,
	}, newClock(), "BACK-END")

	card := kanban.Card{DependsOn: []string{"CD-DANGLING"}}
	err := svc.checkDependenciesDone(context.Background(), card)
	if err == nil {
		t.Fatal("expected error for dangling dependency")
	}
	if !errors.Is(err, kanban.ErrNotFound) {
		t.Errorf("must preserve ErrNotFound, got %v", err)
	}
	if !strings.Contains(err.Error(), "CD-DANGLING") {
		t.Errorf("error must name the dangling dependency, got %q", err.Error())
	}
}
