package dmapp_test

// This file contains unit tests for ConformanceService. It uses a fake
// ConformanceChecker (prefixed "conf" to avoid collision with existing fakes)
// and exercises the Check / Gate methods.

import (
	"context"
	"errors"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ---------------------------------------------------------------------------
// Fake (prefixed conf to avoid naming collision)
// ---------------------------------------------------------------------------

// confFakeChecker is a controllable ConformanceChecker for unit tests.
type confFakeChecker struct {
	results []domainmap.ConformanceResult
	err     error
}

func (f *confFakeChecker) Check(_ context.Context, _ string) ([]domainmap.ConformanceResult, error) {
	return f.results, f.err
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

// TestConformanceService_Check_Delegates verifies that ConformanceService.Check
// returns exactly the results the checker produces.
func TestConformanceService_Check_Delegates(t *testing.T) {
	expected := []domainmap.ConformanceResult{
		{Rule: "r1", Passed: true},
		{Rule: "r2", Passed: false, Violations: []domainmap.Violation{{FQN: "x", Message: "bad"}}},
	}
	svc := dmapp.NewConformanceService(&confFakeChecker{results: expected})

	got, err := svc.Check(context.Background(), "ws-unit")
	if err != nil {
		t.Fatalf("Check: unexpected error: %v", err)
	}
	if len(got) != len(expected) {
		t.Fatalf("Check: want %d results, got %d", len(expected), len(got))
	}
	for i, r := range got {
		if r.Rule != expected[i].Rule {
			t.Errorf("result[%d].Rule: want %q, got %q", i, expected[i].Rule, r.Rule)
		}
		if r.Passed != expected[i].Passed {
			t.Errorf("result[%d].Passed: want %v, got %v", i, expected[i].Passed, r.Passed)
		}
	}
}

// TestConformanceService_Check_PropagatesError verifies that a systemic error
// from the checker is wrapped and returned.
func TestConformanceService_Check_PropagatesError(t *testing.T) {
	sentinel := errors.New("systemic: db unreachable")
	svc := dmapp.NewConformanceService(&confFakeChecker{err: sentinel})

	_, err := svc.Check(context.Background(), "ws-unit")
	if err == nil {
		t.Fatal("Check: expected error, got nil")
	}
	if !errors.Is(err, sentinel) {
		t.Errorf("Check: error chain must contain sentinel; got: %v", err)
	}
}

// TestConformanceGate_AllPassed verifies Gate returns passed=true when all
// ConformanceResult.Passed fields are true.
func TestConformanceGate_AllPassed(t *testing.T) {
	results := []domainmap.ConformanceResult{
		{Rule: "contract-has-implementor", Passed: true},
		{Rule: "ddd-layering", Passed: true},
		{Rule: "orphan-entity", Passed: true},
	}
	svc := dmapp.NewConformanceService(&confFakeChecker{results: results})

	passed, got, err := svc.Gate(context.Background(), "ws-gate")
	if err != nil {
		t.Fatalf("Gate: unexpected error: %v", err)
	}
	if !passed {
		t.Error("Gate: want passed=true (all rules pass), got false")
	}
	if len(got) != len(results) {
		t.Errorf("Gate: want %d results, got %d", len(results), len(got))
	}
}

// TestConformanceGate_OneViolation verifies Gate returns passed=false when any
// rule has Passed==false, and still returns the full result set.
func TestConformanceGate_OneViolation(t *testing.T) {
	results := []domainmap.ConformanceResult{
		{Rule: "contract-has-implementor", Passed: true},
		{Rule: "ddd-layering", Passed: false, Violations: []domainmap.Violation{
			{FQN: "mymod/internal/domain.Svc", Message: "imports infra"},
		}},
		{Rule: "orphan-entity", Passed: true},
	}
	svc := dmapp.NewConformanceService(&confFakeChecker{results: results})

	passed, got, err := svc.Gate(context.Background(), "ws-gate")
	if err != nil {
		t.Fatalf("Gate: unexpected error: %v", err)
	}
	if passed {
		t.Error("Gate: want passed=false (violation exists), got true")
	}
	if len(got) != len(results) {
		t.Errorf("Gate: want %d results, got %d", len(results), len(got))
	}
}

// TestConformanceGate_AllViolations verifies Gate is false when every rule fails.
func TestConformanceGate_AllViolations(t *testing.T) {
	results := []domainmap.ConformanceResult{
		{Rule: "contract-has-implementor", Passed: false, Violations: []domainmap.Violation{{FQN: "Iface", Message: "no impl"}}},
		{Rule: "ddd-layering", Passed: false, Violations: []domainmap.Violation{{FQN: "pkg.X", Message: "bad import"}}},
		{Rule: "orphan-entity", Passed: false, Violations: []domainmap.Violation{{FQN: "pkg.Dead", Message: "orphan"}}},
	}
	svc := dmapp.NewConformanceService(&confFakeChecker{results: results})

	passed, got, err := svc.Gate(context.Background(), "ws-gate")
	if err != nil {
		t.Fatalf("Gate: unexpected error: %v", err)
	}
	if passed {
		t.Error("Gate: want false (all rules fail), got true")
	}
	if len(got) != 3 {
		t.Errorf("Gate: want 3 results, got %d", len(got))
	}
}

// TestConformanceGate_CheckerError verifies Gate propagates systemic errors
// and returns passed=false with nil results.
func TestConformanceGate_CheckerError(t *testing.T) {
	sentinel := errors.New("systemic: db unreachable")
	svc := dmapp.NewConformanceService(&confFakeChecker{err: sentinel})

	passed, results, err := svc.Gate(context.Background(), "ws-gate")
	if err == nil {
		t.Fatal("Gate: expected error, got nil")
	}
	if !errors.Is(err, sentinel) {
		t.Errorf("Gate: error chain must contain sentinel; got: %v", err)
	}
	if passed {
		t.Error("Gate: want passed=false on error, got true")
	}
	if results != nil {
		t.Errorf("Gate: want nil results on error, got %v", results)
	}
}

// TestConformanceGate_EmptyResults verifies Gate returns passed=true for an
// empty workspace (no rules to evaluate, no violations).
func TestConformanceGate_EmptyResults(t *testing.T) {
	svc := dmapp.NewConformanceService(&confFakeChecker{results: []domainmap.ConformanceResult{}})

	passed, got, err := svc.Gate(context.Background(), "ws-empty")
	if err != nil {
		t.Fatalf("Gate empty: unexpected error: %v", err)
	}
	if !passed {
		t.Error("Gate empty: want passed=true (no rules, no violations), got false")
	}
	if len(got) != 0 {
		t.Errorf("Gate empty: want 0 results, got %d", len(got))
	}
}
