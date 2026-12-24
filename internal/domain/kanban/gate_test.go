package kanban

import (
	"testing"
	"time"
)

func ptr(s string) *string { return &s }

func TestNewGate_validation(t *testing.T) {
	if _, err := NewGate("", "doing", "build", "", true, nil); err != ErrEmptyCardID {
		t.Errorf("want ErrEmptyCardID, got %v", err)
	}
	if _, err := NewGate("CD-1", "", "build", "", true, nil); err != ErrEmptyGate {
		t.Errorf("want ErrEmptyGate for empty phase, got %v", err)
	}
	if _, err := NewGate("CD-1", "doing", "", "", true, nil); err != ErrEmptyGate {
		t.Errorf("want ErrEmptyGate for empty name, got %v", err)
	}
	g, err := NewGate("CD-1", "doing", "build", "CI build", true, ptr(AutoVerifyACMet))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if g.Description != "CI build" || !g.Required || g.AutoVerify == nil || *g.AutoVerify != AutoVerifyACMet {
		t.Error("fields not set correctly")
	}
}

func TestGateBlocks_requiredVsOptional(t *testing.T) {
	req, _ := NewGate("CD-1", "doing", "build", "", true, nil) // pending + required
	if !req.Blocks() {
		t.Error("required pending gate must block")
	}

	opt, _ := NewGate("CD-1", "doing", "lint", "", false, nil) // pending + optional
	if opt.Blocks() {
		t.Error("optional gate must never block")
	}

	passed := req
	passed.Status = GatePassed
	if passed.Blocks() {
		t.Error("passed required gate must not block")
	}
}

func TestBuildInitialGateTasks(t *testing.T) {
	phases := []string{"doing", "review", "tested"}
	gates := BuildInitialGateTasks("CD-42", phases)
	if len(gates) != 3 {
		t.Fatalf("want 3 gates, got %d", len(gates))
	}
	for i, g := range gates {
		if g.Phase != phases[i] || !g.Required || g.Status != GatePending {
			t.Errorf("gate[%d] unexpected state: %+v", i, g)
		}
	}
}

func TestBuildInitialGateTasks_emptyCardIDSkipped(t *testing.T) {
	gates := BuildInitialGateTasks("", []string{"doing"})
	if len(gates) != 0 {
		t.Error("invalid cardID should produce no gates")
	}
}

func TestApplyAutoVerifyGates_acMet(t *testing.T) {
	card, _ := NewCard("CD-1", "", "T", "", PriorityHigh, time.Now(), []Criterion{
		{Description: "a", Met: true},
		{Description: "b", Met: true},
	})

	g, _ := NewGate("CD-1", "tested", "ac-gate", "", true, ptr(AutoVerifyACMet))
	result := ApplyAutoVerifyGates(card, []Gate{g})

	if result[0].Status != GatePassed {
		t.Errorf("want GatePassed, got %s", result[0].Status)
	}
	if result[0].MetAt == nil {
		t.Error("MetAt must be set after auto-verify")
	}
}

func TestApplyAutoVerifyGates_acNotMet(t *testing.T) {
	card, _ := NewCard("CD-1", "", "T", "", PriorityHigh, time.Now(), []Criterion{
		{Description: "a", Met: false},
	})
	g, _ := NewGate("CD-1", "tested", "ac-gate", "", true, ptr(AutoVerifyACMet))
	result := ApplyAutoVerifyGates(card, []Gate{g})
	if result[0].Status != GatePending {
		t.Error("gate must remain pending when AC not met")
	}
}

func TestApplyAutoVerifyGates_progress(t *testing.T) {
	card, _ := NewCard("CD-1", "", "T", "", PriorityHigh, time.Now(), nil)
	card.Status = StatusDoing

	g, _ := NewGate("CD-1", "doing", "progress", "", true, ptr(AutoVerifyProgress))
	result := ApplyAutoVerifyGates(card, []Gate{g})
	if result[0].Status != GatePassed {
		t.Errorf("want GatePassed, got %s", result[0].Status)
	}
}

func TestApplyAutoVerifyGates_doesNotMutateOriginal(t *testing.T) {
	card, _ := NewCard("CD-1", "", "T", "", PriorityHigh, time.Now(), []Criterion{
		{Description: "x", Met: true},
		{Description: "y", Met: true},
	})
	g, _ := NewGate("CD-1", "tested", "ac-gate", "", true, ptr(AutoVerifyACMet))
	original := []Gate{g}
	_ = ApplyAutoVerifyGates(card, original)
	if original[0].Status != GatePending {
		t.Error("original slice must not be mutated")
	}
}

func TestAreRequiredGatesMet(t *testing.T) {
	pending, _ := NewGate("CD-1", "tested", "build", "", true, nil)
	passed := pending
	passed.Status = GatePassed
	optional, _ := NewGate("CD-1", "tested", "lint", "", false, nil) // optional pending

	if AreRequiredGatesMet([]Gate{pending}, "tested") {
		t.Error("pending required gate must not be met")
	}
	if !AreRequiredGatesMet([]Gate{passed}, "tested") {
		t.Error("passed required gate must be met")
	}
	if !AreRequiredGatesMet([]Gate{optional}, "tested") {
		t.Error("optional pending gate must not block AreRequiredGatesMet")
	}
	if !AreRequiredGatesMet([]Gate{pending}, "review") {
		t.Error("pending gate in different phase must not affect result")
	}
	if !AreRequiredGatesMet(nil, "tested") {
		t.Error("no gates means vacuously met")
	}
}

func TestGetUnmetRequiredGates(t *testing.T) {
	a, _ := NewGate("CD-1", "tested", "build", "", true, nil)
	b, _ := NewGate("CD-1", "tested", "lint", "", true, nil)
	b.Status = GatePassed
	opt, _ := NewGate("CD-1", "tested", "optional", "", false, nil)

	unmet := GetUnmetRequiredGates([]Gate{a, b, opt}, "tested")
	if len(unmet) != 1 || unmet[0].Name != "build" {
		t.Errorf("want only 'build', got %v", unmet)
	}
}
