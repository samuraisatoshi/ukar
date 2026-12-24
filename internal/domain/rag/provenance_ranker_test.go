package rag

import "testing"

func TestRankByProvenance_StrictOrderAndDriftWarnings(t *testing.T) {
	nodes := []EvidenceNode{
		{ID: "drifted", Score: 0.8, Provenance: ProvenanceVerified, Drifted: true},
		{ID: "inferred", Score: 0.8, Provenance: ProvenanceInferred},
		{ID: "extracted", Score: 0.8, Provenance: ProvenanceExtracted},
		{ID: "authored", Score: 0.8, Provenance: ProvenanceAuthored},
		{ID: "verified", Score: 0.8, Provenance: ProvenanceVerified},
	}

	ranked := RankByProvenance(nodes)
	wantOrder := []string{"verified", "authored", "extracted", "inferred", "drifted"}
	for i, want := range wantOrder {
		if ranked[i].ID != want {
			t.Fatalf("rank[%d] = %q, want %q (all=%+v)", i, ranked[i].ID, want, ranked)
		}
	}
	if ranked[4].DriftWarning == "" {
		t.Fatal("drifted node must carry explicit DriftWarning")
	}

	// Staleness decay strictly lowers score for older entries.
	if !(StalenessMultiplier(0) > StalenessMultiplier(30) && StalenessMultiplier(30) > StalenessMultiplier(180)) {
		t.Fatal("expected monotonically decreasing staleness multiplier")
	}
}
