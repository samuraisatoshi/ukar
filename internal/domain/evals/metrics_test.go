package evals

import "testing"

func TestMetrics_BoundsAndGateSoundness(t *testing.T) {
	if got := RecallAtK([]string{"a", "b", "c"}, []string{"b", "d"}, 5); got != 0.5 {
		t.Fatalf("expected recall 0.5, got %v", got)
	}
	if got := RecallAtK([]string{"a", "a", "a"}, []string{"a", "b"}, 5); got != 0.5 {
		t.Fatalf("expected dedup recall 0.5, got %v", got)
	}
	if got := ReciprocalRank([]string{"x", "y", "b"}, []string{"b"}); got != 1.0/3.0 {
		t.Fatalf("expected MRR 1/3, got %v", got)
	}
	if got := TokenEfficiency(1500, 1000); got != 0 {
		t.Fatalf("over-budget efficiency must be 0, got %v", got)
	}
	if got := TokenEfficiency(500, 1000); got != 0.75 {
		t.Fatalf("expected 0.75 efficiency, got %v", got)
	}

	th := DefaultThresholds()
	pass := EvaluateReport([]CaseResult{
		{ID: "c1", RecallAt5: 1.0, MRR: 1.0, GroundingRate: 1.0, TokenEfficiency: 0.8, ToolAccurate: true},
	}, th)
	if !pass.Passed || len(pass.Failures) != 0 {
		t.Fatalf("expected pass report, got %+v", pass)
	}

	fail := EvaluateReport([]CaseResult{
		{ID: "c1", RecallAt5: 0.2, MRR: 0.2, GroundingRate: 0.5, TokenEfficiency: 0.4, ToolAccurate: false},
	}, th)
	if fail.Passed || len(fail.Failures) != 5 {
		t.Fatalf("expected 5 gate failures, got %+v", fail)
	}
}
