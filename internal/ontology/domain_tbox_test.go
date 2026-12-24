package ontology

import (
	"testing"

	domainonto "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

func TestLoadDomainTBox_EmbeddedValid(t *testing.T) {
	tb, err := LoadDomainTBox()
	if err != nil {
		t.Fatalf("LoadDomainTBox failed: %v", err)
	}
	if tb.Version != 1 || tb.Hash == "" {
		t.Fatalf("unexpected version/hash: v=%d hash=%q", tb.Version, tb.Hash)
	}

	requiredNodes := []domainonto.NodeKind{
		domainonto.NodeObjective, domainonto.NodeProblem, domainonto.NodeCapability,
		domainonto.NodeBusinessRule, domainonto.NodeInvariant, domainonto.NodeDecision,
		domainonto.NodeConstraint,
	}
	for _, nk := range requiredNodes {
		if _, ok := tb.Classes[string(nk)]; !ok {
			t.Errorf("missing node class %q in domain-tbox.yaml", nk)
		}
	}

	if err := tb.ValidateEdge(string(domainonto.NodeBusinessRule), string(domainonto.EndpointCodeEntity), domainonto.RelEnforcedBy); err != nil {
		t.Fatalf("expected business_rule -> enforced_by -> code_entity to pass: %v", err)
	}
	if err := tb.ValidateEdge(string(domainonto.EndpointKanbanCard), string(domainonto.NodeProblem), domainonto.RelAddresses); err != nil {
		t.Fatalf("expected kanban_card -> addresses -> problem to pass: %v", err)
	}
	if err := tb.ValidateEdge(string(domainonto.EndpointCodeEntity), string(domainonto.NodeObjective), domainonto.RelEnforcedBy); err == nil {
		t.Fatal("expected code_entity -> enforced_by -> objective to fail TBox validation")
	}
}
