// Tests for CD-CARDTASK-ATOMIC-CONTRACT: NewTaskContract must reject
// umbrella (non-atomic) unit_name/acceptance_criteria shapes and accept
// atomic ones unchanged.

package cardtask

import (
	"errors"
	"testing"
)

func validContractArgs() (taskID, cardID, cardSummary string, unit Unit, ac []string) {
	return "CD-1-T01", "CD-1", "summary", Unit{Type: UnitClass, Name: "internal/domain/cardtask.TaskContract"}, []string{"given/when/then one"}
}

func TestNewTaskContract_AtomicUnit_Accepted(t *testing.T) {
	taskID, cardID, cardSummary, unit, ac := validContractArgs()
	c, err := NewTaskContract(taskID, cardID, cardSummary, unit, nil, nil, nil, ac, nil, nil, nil)
	if err != nil {
		t.Fatalf("atomic unit must be accepted, got err: %v", err)
	}
	if c.Unit.Name != unit.Name {
		t.Fatalf("unit name mismatch: got %q want %q", c.Unit.Name, unit.Name)
	}
}

func TestNewTaskContract_UmbrellaUnitName_Rejected(t *testing.T) {
	tests := []struct {
		name     string
		unitName string
	}{
		{"plus separator", "OrderService + PaymentService"},
		{"comma separator", "OrderService, PaymentService"},
		{"semicolon separator", "OrderService; PaymentService"},
		{"ampersand separator", "OrderService & PaymentService"},
		{"portuguese e conjunction", "OrderService e PaymentService"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			taskID, cardID, cardSummary, _, ac := validContractArgs()
			_, err := NewTaskContract(taskID, cardID, cardSummary, Unit{Type: UnitClass, Name: tt.unitName}, nil, nil, nil, ac, nil, nil, nil)
			if !errors.Is(err, ErrNonAtomicUnit) {
				t.Fatalf("unit_name %q must be rejected as non-atomic, got err: %v", tt.unitName, err)
			}
		})
	}
}

func TestNewTaskContract_UnitNameWithPathsAndDots_Accepted(t *testing.T) {
	// "/" and "." are common in fully-qualified module names/paths and must
	// never trip the atomicity guard.
	taskID, cardID, cardSummary, _, ac := validContractArgs()
	unit := Unit{Type: UnitClass, Name: "internal/infra/httpapi/kanban.CardTaskHandlers"}
	if _, err := NewTaskContract(taskID, cardID, cardSummary, unit, nil, nil, nil, ac, nil, nil, nil); err != nil {
		t.Fatalf("path/dot-bearing unit_name must be accepted, got err: %v", err)
	}
}

func TestNewTaskContract_AcceptanceCriteria_OverMaxRejected(t *testing.T) {
	taskID, cardID, cardSummary, unit, _ := validContractArgs()
	ac := []string{"ac1", "ac2", "ac3", "ac4", "ac5", "ac6", "ac7"}
	_, err := NewTaskContract(taskID, cardID, cardSummary, unit, nil, nil, nil, ac, nil, nil, nil)
	if !errors.Is(err, ErrNonAtomicUnit) {
		t.Fatalf("7 acceptance_criteria must be rejected as non-atomic, got err: %v", err)
	}
}

func TestNewTaskContract_AcceptanceCriteria_MaxSixAccepted(t *testing.T) {
	taskID, cardID, cardSummary, unit, _ := validContractArgs()
	ac := []string{"ac1", "ac2", "ac3", "ac4", "ac5", "ac6"}
	if _, err := NewTaskContract(taskID, cardID, cardSummary, unit, nil, nil, nil, ac, nil, nil, nil); err != nil {
		t.Fatalf("6 acceptance_criteria must be accepted, got err: %v", err)
	}
}

func TestNewTaskContract_AcceptanceCriteria_DuplicateRejected(t *testing.T) {
	taskID, cardID, cardSummary, unit, _ := validContractArgs()
	ac := []string{"given/when/then one", "given/when/then two", "given/when/then one"}
	_, err := NewTaskContract(taskID, cardID, cardSummary, unit, nil, nil, nil, ac, nil, nil, nil)
	if !errors.Is(err, ErrNonAtomicUnit) {
		t.Fatalf("duplicate acceptance_criteria must be rejected as non-atomic, got err: %v", err)
	}
}
