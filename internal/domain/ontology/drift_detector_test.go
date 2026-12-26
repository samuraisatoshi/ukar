package ontology

import (
	"testing"
	"time"
)

func TestDetectHashDrift_PureAndDeterministic(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	edges := []OntologyEdge{
		{ID: "e2", WorkspaceID: "ws", FromID: "BR-2", ToKind: EndpointCodeEntity, ToID: "pkg.B", Kind: RelVerifiedBy, Status: StatusVerified, TargetHash: "oldB"},
		{ID: "e1", WorkspaceID: "ws", FromID: "BR-1", ToKind: EndpointCodeEntity, ToID: "pkg.A", Kind: RelEnforcedBy, Status: StatusImplemented, TargetHash: "oldA"},
		{ID: "e3", WorkspaceID: "ws", FromID: "CAP-3", ToKind: EndpointCodeEntity, ToID: "pkg.R", Kind: RelRealizedBy, Status: StatusVerified, TargetHash: "oldR"},
		{ID: "e-fresh", WorkspaceID: "ws", FromID: "BR-3", ToKind: EndpointCodeEntity, ToID: "pkg.C", Kind: RelVerifiedBy, Status: StatusVerified, TargetHash: "sameC"},
		{ID: "e-planned", WorkspaceID: "ws", FromID: "BR-4", ToKind: EndpointCodeEntity, ToID: "pkg.D", Kind: RelEnforcedBy, Status: StatusPlanned, TargetHash: "oldD"},
		{ID: "e-drifted", WorkspaceID: "ws", FromID: "BR-5", ToKind: EndpointCodeEntity, ToID: "pkg.E", Kind: RelEnforcedBy, Status: StatusDrifted, TargetHash: "oldE"},
	}
	hashes := map[string]string{
		"pkg.A": "newA",
		"pkg.B": "newB",
		"pkg.R": "newR",
		"pkg.C": "sameC",
		"pkg.D": "newD",
		"pkg.E": "newE",
	}

	got := DetectHashDrift(edges, hashes, now)
	if len(got) != 3 {
		t.Fatalf("want 3 drift findings, got %+v", got)
	}
	if got[0].EdgeID != "e1" || got[0].OldHash != "oldA" || got[0].NewHash != "newA" {
		t.Fatalf("unexpected first finding: %+v", got[0])
	}
	if got[1].EdgeID != "e2" || got[1].OldHash != "oldB" || got[1].NewHash != "newB" {
		t.Fatalf("unexpected second finding: %+v", got[1])
	}
	if got[2].EdgeID != "e3" || got[2].OldHash != "oldR" || got[2].NewHash != "newR" {
		t.Fatalf("unexpected third finding: %+v", got[2])
	}
}
