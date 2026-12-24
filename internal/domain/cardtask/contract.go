package cardtask

import (
	"fmt"
	"strings"
)

// UnitType classifies the DDD boundary kind of the work unit a CardTask covers.
// It constrains teammate scope to a single cohesive module (aggregate, class, or
// interface) so prompts remain minimal and focused (RF-16).
type UnitType string

const (
	UnitAggregate UnitType = "aggregate"
	UnitClass     UnitType = "class"
	UnitInterface UnitType = "interface"
)

// Valid reports whether u is a recognised DDD boundary kind.
func (u UnitType) Valid() bool {
	switch u {
	case UnitAggregate, UnitClass, UnitInterface:
		return true
	}
	return false
}

// Unit identifies the concrete module a CardTask is responsible for.
// JSON tags use snake_case (CD-715).
type Unit struct {
	// Type is the DDD boundary kind.
	Type UnitType `json:"type"`
	// Name is the fully-qualified module name (e.g. "domain/cardtask.CardTask").
	Name string `json:"name"`
}

// TaskContract is the immutable specification delivered to a teammate when a
// CardTask is dispatched. It carries everything needed to complete one atomic
// unit of work — and nothing more (RF-16).
//
// The contract is the single source of truth for the teammate; the teammate
// must not request or use additional context beyond what is declared here.
// JSON tags use snake_case (CD-715). Persistence is column-scanned (not JSONB).
type TaskContract struct {
	// TaskID is the stable identifier of the owning CardTask.
	TaskID string `json:"task_id"`
	// CardID is the identifier of the parent Card — preserved for traceability
	// and for the validation gate (RF-17).
	CardID string `json:"card_id"`
	// CardSummary is the only Card-level context provided to the teammate.
	// It is a concise statement of the Card's goal, NOT the full description.
	CardSummary string `json:"card_summary"`
	// Unit is the DDD module this task covers.
	Unit Unit `json:"unit"`
	// Preconditions are the conditions that must hold before work begins.
	Preconditions []string `json:"preconditions,omitempty"`
	// Postconditions are the observable outcomes that must hold after completion.
	Postconditions []string `json:"postconditions,omitempty"`
	// InvariantsRef lists property IDs that must remain valid (formal check
	// targets, used by RF-04 in Fase 3).
	InvariantsRef []string `json:"invariants_ref,omitempty"`
	// AcceptanceCriteria are the given/when/then statements used by the
	// validation gate (RF-17) to verify the Task against its parent Card.
	AcceptanceCriteria []string `json:"acceptance_criteria,omitempty"`
	// Dependencies lists task IDs that must reach validated before this one
	// may be dispatched.
	Dependencies []string `json:"dependencies,omitempty"`
	// SatisfiesCriteria lists indices into the parent Card's acceptance
	// criteria that this task advances — the hard bind between execution unit
	// and declared value delivery (CD-SPRINT-VALUE-BINDING).
	SatisfiesCriteria []int `json:"satisfies_criteria,omitempty"`
	// AllowedTools is the minimum tool subset granted to the teammate.
	// The teammate may not access tools outside this list (RF-16).
	AllowedTools []string `json:"allowed_tools,omitempty"`
	// ImplementsRules lists business rule IDs that this task enforces.
	ImplementsRules []string `json:"implements_rules,omitempty"`
	// TargetsCapability identifies the capability ID that this task realizes.
	TargetsCapability string `json:"targets_capability,omitempty"`
	// AddressesProblems lists problem IDs that this task mitigates or solves.
	AddressesProblems []string `json:"addresses_problems,omitempty"`
}

// NewTaskContract constructs a validated TaskContract. It enforces that the
// fields required for teammate isolation (CardID, CardSummary, Unit) are
// present before the contract may be used for dispatch.
func NewTaskContract(
	taskID, cardID, cardSummary string,
	unit Unit,
	preconditions, postconditions, invariantsRef, acceptanceCriteria, dependencies, allowedTools []string,
	satisfiesCriteria []int,
) (TaskContract, error) {
	if taskID == "" {
		return TaskContract{}, ErrEmptyTaskID
	}
	if cardID == "" {
		return TaskContract{}, ErrEmptyCardID
	}
	if cardSummary == "" {
		return TaskContract{}, ErrEmptyCardSummary
	}
	if unit.Name == "" || unit.Type == "" {
		return TaskContract{}, ErrEmptyUnit
	}
	if !unit.Type.Valid() {
		return TaskContract{}, ErrInvalidUnitType
	}
	if err := validateUnitAtomicity(unit); err != nil {
		return TaskContract{}, err
	}
	if err := validateAcceptanceCriteriaAtomicity(acceptanceCriteria); err != nil {
		return TaskContract{}, err
	}
	return TaskContract{
		TaskID:             taskID,
		CardID:             cardID,
		CardSummary:        cardSummary,
		Unit:               unit,
		Preconditions:      copySlice(preconditions),
		Postconditions:     copySlice(postconditions),
		InvariantsRef:      copySlice(invariantsRef),
		AcceptanceCriteria: copySlice(acceptanceCriteria),
		Dependencies:       copySlice(dependencies),
		AllowedTools:       copySlice(allowedTools),
		SatisfiesCriteria:  copyIntSlice(satisfiesCriteria),
	}, nil
}

// WithOntologyRefs attaches optional business rules, target capability, and problem IDs.
func (c TaskContract) WithOntologyRefs(implementsRules []string, targetsCapability string, addressesProblems []string) TaskContract {
	c.ImplementsRules = copySlice(implementsRules)
	c.TargetsCapability = strings.TrimSpace(targetsCapability)
	c.AddressesProblems = copySlice(addressesProblems)
	return c
}

func copyIntSlice(s []int) []int {
	if s == nil {
		return nil
	}
	cp := make([]int, len(s))
	copy(cp, s)
	return cp
}

func copySlice(s []string) []string {
	if s == nil {
		return nil
	}
	cp := make([]string, len(s))
	copy(cp, s)
	return cp
}

// maxAcceptanceCriteria bounds a single CardTask's acceptance criteria so a
// task stays a single atomic delivery unit rather than an umbrella of many
// (CD-CARDTASK-ATOMIC-CONTRACT). Beyond this, split into multiple tasks.
const maxAcceptanceCriteria = 6

// nonAtomicUnitSeparators are substrings whose presence in unit.Name signals
// several units disguised as one ("guarda-chuva" name) rather than a single
// atomic DDD boundary. Only list-like separators are checked — "/" and "."
// are common and valid in fully-qualified module names/paths and must not
// trip this guard. " & " and " e " require surrounding spaces (word
// boundaries) so they only match the standalone conjunction, never a
// legitimate name fragment (e.g. a path segment or identifier) that merely
// contains the letter e.
var nonAtomicUnitSeparators = []string{" + ", ",", ";", " & ", " e "}

// validateUnitAtomicity rejects a unit.Name that reads as a list of units
// (e.g. "OrderService + PaymentService", "Foo, Bar") instead of one atomic
// DDD boundary.
func validateUnitAtomicity(unit Unit) error {
	for _, sep := range nonAtomicUnitSeparators {
		if strings.Contains(unit.Name, sep) {
			return fmt.Errorf(
				"%w: unit_name %q looks like a list of units (it contains %q). "+
					"A CardTask covers exactly one DDD unit. "+
					"Split this into N atomic TaskContracts, one per unit",
				ErrNonAtomicUnit, unit.Name, strings.TrimSpace(sep),
			)
		}
	}
	return nil
}

// validateAcceptanceCriteriaAtomicity rejects an acceptance_criteria list
// that is too large (an umbrella of many deliveries) or contains exact
// duplicates (a sign the list was assembled from more than one task).
func validateAcceptanceCriteriaAtomicity(ac []string) error {
	if n := len(ac); n > maxAcceptanceCriteria {
		return fmt.Errorf(
			"%w: %d acceptance_criteria exceeds the max of %d for one atomic "+
				"task — split into multiple atomic TaskContracts",
			ErrNonAtomicUnit, n, maxAcceptanceCriteria,
		)
	}
	seen := make(map[string]struct{}, len(ac))
	for _, c := range ac {
		if _, dup := seen[c]; dup {
			return fmt.Errorf(
				"%w: duplicate acceptance_criteria %q — remove the duplicate, "+
					"or if it belongs to a different unit of work split it into "+
					"its own atomic TaskContract",
				ErrNonAtomicUnit, c,
			)
		}
		seen[c] = struct{}{}
	}
	return nil
}
