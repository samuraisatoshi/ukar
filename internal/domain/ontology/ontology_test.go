package ontology

import (
	"errors"
	"testing"
	"time"
)

func TestNewOntologyNode_ValidationAndHash(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	meta := map[string]string{"source": "grooming"}

	n, err := NewOntologyNode("BR-001", "ws-1", NodeBusinessRule, "Prevent overdraft", "Balance must remain positive", "", "", "billing", meta, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n.Status != StatusPlanned || n.Criticality != CriticalityMedium {
		t.Fatalf("unexpected defaults: status=%q criticality=%q", n.Status, n.Criticality)
	}
	if n.ContentHash == "" {
		t.Fatal("expected non-empty ContentHash")
	}

	// Mutating caller map must not affect node metadata.
	meta["source"] = "mutated"
	if n.Metadata["source"] != "grooming" {
		t.Fatalf("metadata aliased caller map: %v", n.Metadata)
	}

	n2, err := NewOntologyNode("BR-001", "ws-1", NodeBusinessRule, "Prevent overdraft", "Balance must remain positive", StatusVerified, CriticalityMedium, "billing", map[string]string{"source": "grooming"}, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n.ContentHash != n2.ContentHash {
		t.Fatalf("expected identical semantic ContentHash, got %s vs %s", n.ContentHash, n2.ContentHash)
	}

	cases := []struct {
		name string
		fn   func() error
		want error
	}{
		{"empty id", func() error { _, e := NewOntologyNode("", "ws", NodeObjective, "t", "", "", "", "", nil, now); return e }, ErrEmptyID},
		{"empty ws", func() error { _, e := NewOntologyNode("id", "", NodeObjective, "t", "", "", "", "", nil, now); return e }, ErrEmptyWorkspace},
		{"bad kind", func() error { _, e := NewOntologyNode("id", "ws", "bad", "t", "", "", "", "", nil, now); return e }, ErrInvalidNodeKind},
		{"empty title", func() error { _, e := NewOntologyNode("id", "ws", NodeObjective, "  ", "", "", "", "", nil, now); return e }, ErrEmptyTitle},
		{"bad status", func() error { _, e := NewOntologyNode("id", "ws", NodeObjective, "t", "", "bad", "", "", nil, now); return e }, ErrInvalidStatus},
		{"bad crit", func() error { _, e := NewOntologyNode("id", "ws", NodeObjective, "t", "", "", "bad", "", nil, now); return e }, ErrInvalidCriticality},
	}
	for _, tc := range cases {
		if err := tc.fn(); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestNewOntologyEdge_ValidationAndClamping(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	e, err := NewOntologyEdge("", "ws-1", EndpointOntology, "BR-001", EndpointCodeEntity, "pkg.ApplyDelta", RelEnforcedBy, "", "", 1.5, "file.go:10", "abc", nil, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if e.ID == "" || e.Confidence != 1.0 || e.Status != StatusPlanned || e.Provenance != ProvenanceAuthored {
		t.Fatalf("unexpected edge defaults: %+v", e)
	}

	eNeg, err := NewOntologyEdge("", "ws-1", EndpointOntology, "BR-001", EndpointCodeEntity, "pkg.ApplyDelta", RelEnforcedBy, StatusVerified, ProvenanceVerifiedTest, -0.4, "", "", nil, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if eNeg.Confidence != 0 {
		t.Fatalf("expected confidence clamped to 0, got %v", eNeg.Confidence)
	}
	if e.ID != eNeg.ID {
		t.Fatalf("expected deterministic canonical ID, got %s vs %s", e.ID, eNeg.ID)
	}

	if _, err := NewOntologyEdge("", "ws-1", EndpointOntology, "BR-1", EndpointOntology, "BR-1", RelProtects, "", "", 1, "", "", nil, now); !errors.Is(err, ErrSelfEdge) {
		t.Fatalf("expected ErrSelfEdge, got %v", err)
	}
	if _, err := NewOntologyEdge("", "ws-1", EndpointOntology, "BR-1", EndpointCodeEntity, "X", "bad_rel", "", "", 1, "", "", nil, now); !errors.Is(err, ErrInvalidEdgeKind) {
		t.Fatalf("expected ErrInvalidEdgeKind, got %v", err)
	}
}

func TestTBox_SubsumptionAndValidateEdge(t *testing.T) {
	tb := TBox{
		Version: 1,
		Classes: map[string]ClassSpec{
			"entity":        {Abstract: true},
			"intent":        {Parent: "entity", Abstract: true},
			"semantic":      {Parent: "entity", Abstract: true},
			"artifact":      {Parent: "entity", Abstract: true},
			"objective":     {Parent: "intent"},
			"business_rule": {Parent: "semantic"},
			"code_entity":   {Parent: "artifact"},
		},
		Relations: map[RelationKind]RelationSpec{
			RelProtects:   {Domain: []string{"semantic"}, Range: []string{"intent"}},
			RelEnforcedBy: {Domain: []string{"business_rule"}, Range: []string{"code_entity"}},
		},
	}

	if !tb.IsSubClassOf("business_rule", "entity") {
		t.Fatal("expected business_rule to be subclass of entity")
	}
	if tb.IsSubClassOf("objective", "semantic") {
		t.Fatal("objective must not be subclass of semantic")
	}
	if err := tb.ValidateEdge("business_rule", "objective", RelProtects); err != nil {
		t.Fatalf("expected valid edge, got %v", err)
	}
	if err := tb.ValidateEdge("objective", "code_entity", RelEnforcedBy); !errors.Is(err, ErrTBoxViolation) {
		t.Fatalf("expected ErrTBoxViolation, got %v", err)
	}
}
