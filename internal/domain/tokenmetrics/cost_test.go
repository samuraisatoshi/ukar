package tokenmetrics_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/tokenmetrics"
)

// TestComputeCostUSD_ContextTierSuffix: a context-tier suffix like [1m] must
// resolve to the base model's pricing, not the default (CD-776). 1M input + 1M
// output makes the per-1M rates read directly as USD.
func TestComputeCostUSD_ContextTierSuffix(t *testing.T) {
	t.Parallel()
	const m = 1_000_000
	cases := []struct {
		name  string
		model string
		want  float64 // input(1M)*inRate + output(1M)*outRate
	}{
		{"opus_base", "claude-opus-4-8", 15.0 + 75.0},
		{"opus_1m_variant", "claude-opus-4-8[1m]", 15.0 + 75.0}, // must match base, NOT default (3+15)
		{"sonnet_1m_variant", "claude-sonnet-4-6[1m]", 3.0 + 15.0},
		{"unknown_model_default", "some-other-model", 3.0 + 15.0},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := tokenmetrics.ComputeCostUSD(tc.model, m, m)
			if got != tc.want {
				t.Errorf("ComputeCostUSD(%q) = %v, want %v", tc.model, got, tc.want)
			}
		})
	}
}
