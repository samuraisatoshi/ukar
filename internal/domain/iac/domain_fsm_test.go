package iac

import "testing"

// TestCanApply exhaustively covers the FSM truth-table for all valid and
// invalid transitions, plus invalid status values.
func TestCanApply(t *testing.T) {
	cases := []struct {
		from DomainStatus
		to   DomainStatus
		want bool
	}{
		// --- valid transitions ---
		{DomainStatusPlanned, DomainStatusApplied, true},
		{DomainStatusPlanned, DomainStatusFailed, true},
		{DomainStatusApplied, DomainStatusDrifted, true},
		{DomainStatusApplied, DomainStatusApplied, true}, // re-apply idempotent
		{DomainStatusDrifted, DomainStatusApplied, true},
		{DomainStatusDrifted, DomainStatusFailed, true},
		{DomainStatusFailed, DomainStatusApplied, true},

		// --- invalid transitions ---
		{DomainStatusPlanned, DomainStatusDrifted, false},
		{DomainStatusPlanned, DomainStatusPlanned, false},
		{DomainStatusApplied, DomainStatusPlanned, false},
		{DomainStatusApplied, DomainStatusFailed, false},
		{DomainStatusDrifted, DomainStatusPlanned, false},
		{DomainStatusDrifted, DomainStatusDrifted, false},
		{DomainStatusFailed, DomainStatusFailed, false},
		{DomainStatusFailed, DomainStatusDrifted, false},
		{DomainStatusFailed, DomainStatusPlanned, false},

		// --- unrecognised status values ---
		{"", DomainStatusApplied, false},
		{DomainStatusApplied, "", false},
		{"unknown", DomainStatusApplied, false},
		{DomainStatusApplied, "unknown", false},
	}

	for _, tc := range cases {
		got := CanApply(tc.from, tc.to)
		if got != tc.want {
			t.Errorf("CanApply(%q, %q) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestAllowedFromPlanned(t *testing.T) {
	got := AllowedFrom(DomainStatusPlanned)
	if len(got) != 2 {
		t.Fatalf("AllowedFrom(planned): want 2, got %d: %v", len(got), got)
	}
	has := func(s DomainStatus) bool {
		for _, v := range got {
			if v == s {
				return true
			}
		}
		return false
	}
	if !has(DomainStatusApplied) || !has(DomainStatusFailed) {
		t.Errorf("AllowedFrom(planned) must contain applied and failed, got %v", got)
	}
}

func TestAllowedFromApplied(t *testing.T) {
	got := AllowedFrom(DomainStatusApplied)
	if len(got) != 2 {
		t.Fatalf("AllowedFrom(applied): want 2, got %d: %v", len(got), got)
	}
}

func TestAllowedFromFailed(t *testing.T) {
	got := AllowedFrom(DomainStatusFailed)
	if len(got) != 1 || got[0] != DomainStatusApplied {
		t.Errorf("AllowedFrom(failed) must be [applied], got %v", got)
	}
}

func TestAllowedFromReturnsFreshCopy(t *testing.T) {
	got := AllowedFrom(DomainStatusPlanned)
	if len(got) == 0 {
		t.Fatal("AllowedFrom(planned) must not be empty")
	}
	original := got[0]
	got[0] = "MUTATED"

	again := AllowedFrom(DomainStatusPlanned)
	if again[0] == "MUTATED" {
		t.Error("AllowedFrom must return a fresh copy; mutation leaked into the table")
	}
	_ = original
}

func TestAllowedFromUnknown(t *testing.T) {
	got := AllowedFrom("unknown")
	if len(got) != 0 {
		t.Errorf("AllowedFrom(unknown): want empty, got %v", got)
	}
}
