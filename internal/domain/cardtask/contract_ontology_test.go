package cardtask

import (
	"reflect"
	"testing"
)

func TestTaskContract_WithOntologyRefs(t *testing.T) {
	c, err := NewTaskContract(
		"CT-1", "CD-1", "Implement rule check",
		Unit{Type: UnitClass, Name: "app/ontology.Checker"},
		nil, nil, []string{"INV-1"}, []string{"AC1"}, nil, nil, []int{0},
	)
	if err != nil {
		t.Fatalf("new contract: %v", err)
	}
	c = c.WithOntologyRefs([]string{"BR-1", "BR-2"}, "CAP-1", []string{"PROB-1"})

	if !reflect.DeepEqual(c.ImplementsRules, []string{"BR-1", "BR-2"}) {
		t.Fatalf("expected ImplementsRules [BR-1 BR-2], got %v", c.ImplementsRules)
	}
	if c.TargetsCapability != "CAP-1" {
		t.Fatalf("expected TargetsCapability CAP-1, got %q", c.TargetsCapability)
	}
	if !reflect.DeepEqual(c.AddressesProblems, []string{"PROB-1"}) {
		t.Fatalf("expected AddressesProblems [PROB-1], got %v", c.AddressesProblems)
	}
}
