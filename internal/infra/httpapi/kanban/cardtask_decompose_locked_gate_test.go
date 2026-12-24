// Test for CD-KANBAN-CREATION-GATE: cardtask.decompose must require every
// unit's SatisfiesCriteria when the parent card is an emergent addition to an
// already-locked (active) sprint — and the request→UnitHint wiring for
// satisfies_criteria itself, which previously silently dropped the field.
package kbhttp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeLockedSprintRepo struct{ sprints map[string]kanban.Sprint }

func (f *fakeLockedSprintRepo) GetSprint(_ context.Context, id string) (kanban.Sprint, error) {
	sp, ok := f.sprints[id]
	if !ok {
		return kanban.Sprint{}, kanban.ErrNotFound
	}
	return sp, nil
}
func (f *fakeLockedSprintRepo) ListSprints(context.Context) ([]kanban.Sprint, error) { return nil, nil }
func (f *fakeLockedSprintRepo) ListSprintsFiltered(context.Context, kanban.SprintStatus, string, int, int) ([]kanban.Sprint, int, error) {
	return nil, 0, nil
}
func (f *fakeLockedSprintRepo) SaveSprint(context.Context, kanban.Sprint) error       { return nil }
func (f *fakeLockedSprintRepo) AddDependency(context.Context, string, string) error   { return nil }
func (f *fakeLockedSprintRepo) RemoveDependency(context.Context, string, string) error {
	return nil
}
func (f *fakeLockedSprintRepo) AddInvariant(context.Context, string, string) error { return nil }
func (f *fakeLockedSprintRepo) RemoveInvariant(context.Context, string, string) error {
	return nil
}

func TestRequiresSatisfiesCriteria_EmergentInActiveSprint_True(t *testing.T) {
	a := &kanbanCardAdapter{sprints: &fakeLockedSprintRepo{sprints: map[string]kanban.Sprint{
		"SP-1": {ID: "SP-1", Status: kanban.SprintActive},
	}}}
	card := kanban.Card{SprintID: "SP-1", Origin: kanban.OriginEmergent}
	if !a.requiresSatisfiesCriteria(context.Background(), card) {
		t.Fatal("emergent card in an active sprint must require SatisfiesCriteria")
	}
}

func TestRequiresSatisfiesCriteria_PlannedInActiveSprint_False(t *testing.T) {
	a := &kanbanCardAdapter{sprints: &fakeLockedSprintRepo{sprints: map[string]kanban.Sprint{
		"SP-1": {ID: "SP-1", Status: kanban.SprintActive},
	}}}
	card := kanban.Card{SprintID: "SP-1", Origin: kanban.OriginPlanned}
	if a.requiresSatisfiesCriteria(context.Background(), card) {
		t.Fatal("a planned card within the original plan must not be forced — SatisfiesCriteria stays optional")
	}
}

func TestRequiresSatisfiesCriteria_EmergentInPlanningSprint_False(t *testing.T) {
	a := &kanbanCardAdapter{sprints: &fakeLockedSprintRepo{sprints: map[string]kanban.Sprint{
		"SP-1": {ID: "SP-1"}, // zero value Status = planning, not active
	}}}
	card := kanban.Card{SprintID: "SP-1", Origin: kanban.OriginEmergent}
	if a.requiresSatisfiesCriteria(context.Background(), card) {
		t.Fatal("sprint not yet locked — SatisfiesCriteria stays optional even for an emergent card")
	}
}

func TestRequiresSatisfiesCriteria_NoSprintsWired_FailsOpen(t *testing.T) {
	a := &kanbanCardAdapter{}
	card := kanban.Card{SprintID: "SP-1", Origin: kanban.OriginEmergent}
	if a.requiresSatisfiesCriteria(context.Background(), card) {
		t.Fatal("without a wired SprintRepo the gate must fail open (false), never block decompose")
	}
}

func TestRequiresSatisfiesCriteria_NoSprintID_False(t *testing.T) {
	a := &kanbanCardAdapter{sprints: &fakeLockedSprintRepo{sprints: map[string]kanban.Sprint{}}}
	card := kanban.Card{Origin: kanban.OriginEmergent}
	if a.requiresSatisfiesCriteria(context.Background(), card) {
		t.Fatal("draft/backlog card with no sprint_id must never be gated (CD-KANBAN-CREATION-GATE scope)")
	}
}
