package kanban

import (
	"strings"
	"testing"
)

func TestReviewPolicy_EvaluateTierAndHardFloor(t *testing.T) {
	p := DefaultReviewPolicy("ws-1")

	cases := []struct {
		name string
		d    DDR
		want DDRReviewTier
	}{
		{"local reversible", DDR{Reversibility: DDRReversible, BlastRadius: DDRBlastLocal}, DDRTierAuto},
		{"module reversible", DDR{Reversibility: DDRReversible, BlastRadius: DDRBlastModule}, DDRTierPeerAgent},
		{"cross domain", DDR{Reversibility: DDRReversible, BlastRadius: DDRBlastCrossDomain}, DDRTierHumanRequired},
		{"infra", DDR{Reversibility: DDRReversible, BlastRadius: DDRBlastInfra}, DDRTierHumanRequired},
		{"one way door", DDR{Reversibility: DDROneWayDoor, BlastRadius: DDRBlastLocal}, DDRTierHumanRequired},
		{"forced override", DDR{Reversibility: DDRReversible, BlastRadius: DDRBlastLocal, ForcedOverride: true}, DDRTierHumanRequired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.EvaluateTier(tc.d); got != tc.want {
				t.Fatalf("EvaluateTier = %q, want %q", got, tc.want)
			}
		})
	}

	// Custom empty policy must NEVER downgrade forced_override below human_required.
	empty := ReviewPolicy{WorkspaceID: "ws-1", Rules: []ReviewPolicyRule{}}
	if got := empty.EvaluateTier(DDR{ForcedOverride: true}); got != DDRTierHumanRequired {
		t.Fatalf("empty policy downgraded forced_override to %q", got)
	}
	if md := p.RenderMarkdown(); !strings.Contains(md, p.ComputeHash()) || !strings.Contains(md, "human_required") {
		t.Fatalf("unexpected markdown projection:\n%s", md)
	}
}

func TestDDR_ComputeContentHashChangesOnMaterialEdit(t *testing.T) {
	base := DDR{
		Title:                "Choose Postgres",
		Decision:             "Use Postgres 16",
		AlternativesRejected: []string{"SQLite"},
		Rationale:            "Multi-writer safety",
		Reversibility:        DDROneWayDoor,
		BlastRadius:          DDRBlastInfra,
	}
	h1 := base.ComputeContentHash()
	if h1 == "" {
		t.Fatal("expected non-empty hash")
	}
	if h2 := base.ComputeContentHash(); h2 != h1 {
		t.Fatalf("hash not deterministic: %q != %q", h1, h2)
	}
	edited := base
	edited.Decision = "Use SQLite"
	if edited.ComputeContentHash() == h1 {
		t.Fatal("expected hash change when decision text changes")
	}
}
