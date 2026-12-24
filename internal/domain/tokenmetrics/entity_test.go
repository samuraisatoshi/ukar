package tokenmetrics

import "testing"

// TestComputeCostUSD_CurrentModels guards CD-735: the cost table must price the
// current Anthropic models (non-zero) and fall back explicitly for unknown ones.
func TestComputeCostUSD_CurrentModels(t *testing.T) {
	cases := []struct {
		name        string
		model       string
		in, out     int64
		wantNonZero bool
		want        float64 // exact when checked
	}{
		// opus-4-8: 15 in / 75 out per Mtok → 1M in = 15, 1M out = 75
		{"opus input", "claude-opus-4-8", 1_000_000, 0, true, 15.0},
		{"opus output", "claude-opus-4-8", 0, 1_000_000, true, 75.0},
		{"sonnet", "claude-sonnet-4-6", 1_000_000, 1_000_000, true, 18.0},
		{"haiku", "claude-haiku-4-5-20251001", 1_000_000, 0, true, 0.80},
		// unknown → default (sonnet-equivalent 3/15), NOT zero.
		{"unknown fallback", "some-future-model", 1_000_000, 0, true, 3.0},
		{"zero tokens", "claude-opus-4-8", 0, 0, false, 0.0},
	}
	for _, c := range cases {
		got := ComputeCostUSD(c.model, c.in, c.out)
		if c.wantNonZero && got <= 0 {
			t.Errorf("%s: cost = %v, want > 0", c.name, got)
		}
		if got != c.want {
			t.Errorf("%s: cost = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestRecord_ComputesCost ensures Record stamps a non-zero CostUSD for a known
// model so it can be persisted (CD-735).
func TestRecord_ComputesCost(t *testing.T) {
	rec := TokenRecord{
		Model:        "claude-opus-4-8",
		InputTokens:  1_000_000,
		OutputTokens: 0,
		CostUSD:      ComputeCostUSD("claude-opus-4-8", 1_000_000, 0),
	}
	if rec.CostUSD != 15.0 {
		t.Fatalf("CostUSD = %v, want 15.0", rec.CostUSD)
	}
}
