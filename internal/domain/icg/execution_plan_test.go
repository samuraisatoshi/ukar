package icg

import (
	"reflect"
	"testing"
)

func TestCanTransitionPlan(t *testing.T) {
	cases := []struct {
		name string
		from PlanStatus
		to   PlanStatus
		want bool
	}{
		{"draft to validated", PlanDraft, PlanValidated, true},
		{"validated to approved", PlanValidated, PlanApproved, true},
		{"validated to stale", PlanValidated, PlanStale, true},
		{"approved to compiled", PlanApproved, PlanCompiled, true},
		{"approved to stale", PlanApproved, PlanStale, true},
		{"compiled to executed", PlanCompiled, PlanExecuted, true},
		{"compiled to stale", PlanCompiled, PlanStale, true},
		{"executed to verified", PlanExecuted, PlanVerified, true},
		{"stale to draft", PlanStale, PlanDraft, true},
		{"draft to approved skips validated", PlanDraft, PlanApproved, false},
		{"validated to compiled skips approved", PlanValidated, PlanCompiled, false},
		{"stale to validated forbidden", PlanStale, PlanValidated, false},
		{"stale to approved forbidden", PlanStale, PlanApproved, false},
		{"verified is terminal", PlanVerified, PlanDraft, false},
		{"unknown from status", PlanStatus("bogus"), PlanDraft, false},
		{"unknown to status", PlanDraft, PlanStatus("bogus"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanTransitionPlan(tc.from, tc.to); got != tc.want {
				t.Errorf("CanTransitionPlan(%q, %q) = %v, want %v", tc.from, tc.to, got, tc.want)
			}
		})
	}
}

func TestAllowedPlanTransitions(t *testing.T) {
	got := AllowedPlanTransitions(PlanValidated)
	want := []PlanStatus{PlanApproved, PlanStale}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("AllowedPlanTransitions(validated) = %v, want %v", got, want)
	}

	// Returned slice must be a fresh copy — mutating it must not corrupt the
	// canonical table.
	got[0] = PlanExecuted
	if again := AllowedPlanTransitions(PlanValidated); !reflect.DeepEqual(again, want) {
		t.Errorf("mutating the returned slice corrupted planTransitions: got %v, want %v", again, want)
	}

	if got := AllowedPlanTransitions(PlanStatus("bogus")); len(got) != 0 {
		t.Errorf("AllowedPlanTransitions(bogus) = %v, want empty", got)
	}
}

func TestIsPlanTerminal(t *testing.T) {
	if !IsPlanTerminal(PlanVerified) {
		t.Error("PlanVerified should be terminal")
	}
	if IsPlanTerminal(PlanDraft) {
		t.Error("PlanDraft should not be terminal")
	}
	if IsPlanTerminal(PlanStale) {
		t.Error("PlanStale should not be terminal (stale -> draft)")
	}
}

func TestPlanStatusValid(t *testing.T) {
	for _, s := range []PlanStatus{PlanDraft, PlanValidated, PlanApproved, PlanCompiled, PlanExecuted, PlanVerified, PlanStale} {
		if !s.Valid() {
			t.Errorf("%q should be a valid PlanStatus", s)
		}
	}
	if PlanStatus("bogus").Valid() {
		t.Error(`"bogus" should not be a valid PlanStatus`)
	}
}

func TestExecutionPlanID(t *testing.T) {
	got := ExecutionPlanID("competitor-discovery", "dev")
	want := "icg-plan-competitor-discovery-dev"
	if got != want {
		t.Errorf("ExecutionPlanID() = %q, want %q", got, want)
	}
}
