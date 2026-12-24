package kanban_test

import (
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func groomedCard(id string) kanban.Card {
	now := time.Now()
	c, _ := kanban.NewCard(id, "", "Test card", "[[desc]]", kanban.PriorityHigh, now, nil)
	c.Status = kanban.StatusGrooming
	c.ScopeDoc = "obsidian-vault/cards/" + id + ".md"
	c.Criteria = []kanban.Criterion{
		{Description: "AC1: specific criterion one"},
		{Description: "AC2: specific criterion two"},
	}
	return c
}

// TestNextStep_Groomed_ReturnsGroomingValidate: a groomed card in grooming
// status must recommend running grooming-validate, not jumping to ready.
func TestNextStep_Groomed_ReturnsGroomingValidate(t *testing.T) {
	t.Parallel()
	c := groomedCard("CD-424")
	a := kanban.NextStep(c)

	if a.Intent != "grooming-validate" {
		t.Errorf("Intent = %q, want grooming-validate", a.Intent)
	}
	if a.Tool != "kanban.grooming-validate" {
		t.Errorf("Tool = %q, want kanban.grooming-validate", a.Tool)
	}
	if a.Args["card_id"] != "CD-424" {
		t.Errorf("Args[card_id] = %q, want CD-424", a.Args["card_id"])
	}
	if a.Blocked {
		t.Error("Action must not be blocked")
	}
}

// TestNextStepWithGates_NoGates_ReturnsGroomingValidate: no gates means
// grooming-validate has not been run yet — recommend it.
func TestNextStepWithGates_NoGates_ReturnsGroomingValidate(t *testing.T) {
	t.Parallel()
	c := groomedCard("CD-424")
	a := kanban.NextStepWithGates(c, nil)

	if a.Intent != "grooming-validate" {
		t.Errorf("Intent = %q, want grooming-validate", a.Intent)
	}
}

// TestNextStepWithGates_PendingGate_Blocked: a pending gate blocks advancement.
func TestNextStepWithGates_PendingGate_Blocked(t *testing.T) {
	t.Parallel()
	c := groomedCard("CD-424")
	gate, _ := kanban.NewGate("CD-424", "grooming", "sdd-tla", "spec required", true, nil)
	a := kanban.NextStepWithGates(c, []kanban.Gate{gate})

	if !a.Blocked {
		t.Error("action must be blocked when a gate is pending")
	}
	if a.ToStatus == kanban.StatusReady {
		t.Error("must not recommend ready with pending gate")
	}
}

// TestNextStepWithGates_AllGatesPassed_ReturnsReady: all gates resolved →
// recommend ready.
func TestNextStepWithGates_AllGatesPassed_ReturnsReady(t *testing.T) {
	t.Parallel()
	c := groomedCard("CD-424")
	gate, _ := kanban.NewGate("CD-424", "grooming", "sdd-tla", "spec required", true, nil)
	gate.Status = kanban.GatePassed
	gate.Evidence = "spec validated"
	gate.ResolvedAt = time.Now()
	a := kanban.NextStepWithGates(c, []kanban.Gate{gate})

	if a.Intent != "ready" {
		t.Errorf("Intent = %q, want ready", a.Intent)
	}
	if a.ToStatus != kanban.StatusReady {
		t.Errorf("ToStatus = %q, want ready", a.ToStatus)
	}
	if a.Blocked {
		t.Error("action must not be blocked when all gates resolved")
	}
}

// TestNextStepWithGates_NonGroomingCard_UnaffectedByGates: gates are only
// consulted for grooming status; other statuses use the base FSM.
func TestNextStepWithGates_NonGroomingCard_UnaffectedByGates(t *testing.T) {
	t.Parallel()
	now := time.Now()
	c, _ := kanban.NewCard("CD-424", "", "t", "[[d]]", kanban.PriorityHigh, now, nil)
	c.Status = kanban.StatusDoing
	gate, _ := kanban.NewGate("CD-424", "grooming", "sdd-tla", "spec required", true, nil)

	a := kanban.NextStepWithGates(c, []kanban.Gate{gate})

	if a.Intent != "review" {
		t.Errorf("Intent = %q, want review for doing card", a.Intent)
	}
}
