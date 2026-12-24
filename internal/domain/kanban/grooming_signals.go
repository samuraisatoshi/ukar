package kanban

// TlaInvariantThreshold is the minimum number of declared invariants that, when
// combined with a non-deterministic state space, justifies the cost of a formal
// TLA+/TLC specification. Below it, invariants over deterministic sequential
// logic are better served by tests/types (EP-078 W2 policy; 3 = more
// conservative).
const TlaInvariantThreshold = 2

// GroomingSignalInput is the fully deterministic input to the L0 backbone
// (CD-772 / EP-078 W2). Every field is derived without any LLM call, so
// EvaluateGroomingSignals is reproducible by construction. The integration
// layer is responsible for deriving these fields from the card + cardtasks.
type GroomingSignalInput struct {
	// HasScopeDoc is true when the card has a linked scope document.
	HasScopeDoc bool
	// CriteriaCount is the number of acceptance criteria on the card.
	CriteriaCount int
	// TaskContractComplete is true when at least one cardtask carries a complete
	// TaskContract (card_summary + unit + >=1 postcondition).
	TaskContractComplete bool
	// InvariantCount = count(cardtask.invariants_ref + security postconditions).
	InvariantCount int
	// HasNondeterministicStateSpace is true when the work touches a
	// non-deterministic domain (concurrency, broker, distributed, state-machine,
	// protocol, consensus) or carries an explicit risk tag.
	HasNondeterministicStateSpace bool
}

// GroomingSignals is the deterministic verdict emitted by the L0 backbone. It
// carries the two orthogonal signals plus human-readable reasons. The LLM (L1)
// may attach advisory notes on top but never mutates these booleans.
type GroomingSignals struct {
	// SddComplete is true when the SDD is structurally complete (scope doc + AC
	// floor + TaskContract). Always evaluated.
	SddComplete bool `json:"sdd_complete"`
	// TlaRequired is true only when invariants AND non-determinism both clear the
	// bar. Conditional.
	TlaRequired bool `json:"tla_required"`
	// Reasons explains the verdict deterministically (stable ordering).
	Reasons []string `json:"reasons,omitempty"`
}

// EvaluateGroomingSignals is the L0 deterministic backbone (EP-078 W2). It is a
// pure function: identical input always yields identical output, with zero LLM
// involvement. SDD-completeness is a structural presence check; TLA-required
// trades invariant value against the cost of simulating a non-deterministic
// state space.
func EvaluateGroomingSignals(in GroomingSignalInput) GroomingSignals {
	var reasons []string

	sddComplete := in.HasScopeDoc && in.CriteriaCount >= MinCriteriaFloor && in.TaskContractComplete
	if !in.HasScopeDoc {
		reasons = append(reasons, "sdd: missing scope document")
	}
	if in.CriteriaCount < MinCriteriaFloor {
		reasons = append(reasons, "sdd: acceptance criteria below floor")
	}
	if !in.TaskContractComplete {
		reasons = append(reasons, "sdd: no complete TaskContract (card_summary + unit + postcondition)")
	}

	tlaRequired := in.InvariantCount >= TlaInvariantThreshold && in.HasNondeterministicStateSpace
	if tlaRequired {
		reasons = append(reasons, "tla: invariants x non-deterministic state space justify formal spec")
	}

	return GroomingSignals{
		SddComplete: sddComplete,
		TlaRequired: tlaRequired,
		Reasons:     reasons,
	}
}
