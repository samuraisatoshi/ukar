package main

import (
	"testing"

	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

func TestParseOntologyProposals_FiltersHallucinatedEvidence(t *testing.T) {
	allowed := map[string]struct{}{
		"internal/domain/order.go:18": {},
	}
	raw := "```json\n[\n" +
		`{"node_id":"INV-ORDER-TOTAL","kind":"invariant","title":"Order total stays non-negative","description":"Reject negative sums.","symbol_fqn":"order.Total","evidence_ref":"internal/domain/order.go:18"},` + "\n" +
		`{"node_id":"INV-FAKE","kind":"invariant","title":"Hallucinated citation","symbol_fqn":"order.Fake","evidence_ref":"internal/domain/order.go:999"},` + "\n" +
		`{"node_id":"BAD-KIND","kind":"objective","title":"Disallowed kind","evidence_ref":"internal/domain/order.go:18"}` + "\n" +
		"]\n```"

	got := parseOntologyProposals(raw, allowed)
	if len(got) != 1 {
		t.Fatalf("expected 1 valid proposal, got %d: %+v", len(got), got)
	}
	if got[0].NodeID != "INV-ORDER-TOTAL" || got[0].Kind != ontodomain.NodeInvariant || got[0].EvidenceRef != "internal/domain/order.go:18" {
		t.Fatalf("unexpected proposal: %+v", got[0])
	}
}
