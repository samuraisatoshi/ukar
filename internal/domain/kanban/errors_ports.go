package kanban

import "errors"

// Port- and governance-flow sentinel errors. These are returned by repository
// adapters and application services (not by domain constructors, whose
// sentinels live in errors.go). Callers compare with errors.Is.
var (
	// ErrNotFound is returned by repositories when a requested card, sprint,
	// epic, or gate does not exist.
	ErrNotFound = errors.New("kanban: not found")

	// ErrWipExceeded is returned when moving a card into a column would exceed
	// that column's WIP limit (governance: WIP enforcement).
	ErrWipExceeded = errors.New("kanban: WIP limit exceeded for column")

	// ErrInvalidTransition is returned when a requested status change is not
	// permitted by the governance FSM (see CanMove).
	ErrInvalidTransition = errors.New("kanban: invalid status transition")

	// ErrGateNotMet is returned when a card is advanced past a phase that still
	// has unmet (pending or failed) gates.
	ErrGateNotMet = errors.New("kanban: required gate not met for phase")

	// ErrCriteriaNotMet is returned when a card is moved to done while one or
	// more of its acceptance criteria remain unmet (the done gate).
	ErrCriteriaNotMet = errors.New("kanban: all acceptance criteria must be met before done")

	// ErrScopeDocStale is returned when a card is closed but its vault scope doc
	// has not been marked as implemented (CD-843).
	ErrScopeDocStale = errors.New("kanban: scope doc not marked as implemented — update ## Status before closing")

	// ErrNoACsMet is returned when a card with criteria is moved to review
	// without at least one acceptance criterion marked as met. Cards with no
	// criteria defined are exempt.
	ErrNoACsMet = errors.New("kanban: at least one acceptance criterion must be met before review")

	// ErrEpicInProgress is returned when starting an epic while another epic in
	// the workspace is already in_progress (governance rule G-1).
	ErrEpicInProgress = errors.New("kanban: another epic is already in progress (G-1)")

	// ErrApprovalRequired is returned when an epic approval is attempted without
	// an explicit human actor; agents must not self-approve epics.
	ErrApprovalRequired = errors.New("kanban: epic approval requires an explicit human actor")

	// ErrSelfWaiveForbidden is returned when the author agent tries to self-waive
	// a gate, waive formal drift, or clear ontology drift on its own card.
	ErrSelfWaiveForbidden = errors.New("kanban: author cannot self-waive or self-verify own card")

	// ErrDependencyOpen is returned when a card is started while one of its
	// declared dependencies has not yet reached done.
	ErrDependencyOpen = errors.New("kanban: card has unresolved dependencies")

	// ErrSelfDependency is returned when a card is declared to depend on
	// itself, which can never be satisfied.
	ErrSelfDependency = errors.New("kanban: a card cannot depend on itself")

	// ErrDependencyCycle is returned when adding a dependency would introduce a
	// cycle in the dependency graph (the target already depends, transitively,
	// on the card).
	ErrDependencyCycle = errors.New("kanban: dependency would introduce a cycle")

	// ErrSprintSelfDependency is returned when a sprint is declared to depend
	// on itself, which can never be satisfied.
	ErrSprintSelfDependency = errors.New("kanban: a sprint cannot depend on itself")

	// ErrSprintDependencyCycle is returned when adding a sprint dependency
	// would introduce a cycle in the sprint dependency graph.
	ErrSprintDependencyCycle = errors.New("kanban: sprint dependency would introduce a cycle")

	// ErrSprintDependencyOpen is returned when a card without an explicit
	// Card.DependsOn tries to leave ready/doing while its sprint's declared
	// Sprint.DependsOn still has an open (non-closed) predecessor — the
	// implicit dependency-by-value-delivery gate (CD-SPRINT-VALUE-BINDING).
	ErrSprintDependencyOpen = errors.New("kanban: card's sprint has an unresolved sprint dependency")

	// ErrEmptyEvidence is returned when a gate is passed, failed, or skipped
	// without providing non-empty evidence/justification. An audit trail entry
	// with no rationale is meaningless and therefore rejected.
	ErrEmptyEvidence = errors.New("kanban: evidence must not be empty for gate pass/skip/fail")

	// ErrSddTlaPreconditionNotMet is returned when attempting to pass the sdd-tla
	// gate without satisfying both pre-conditions: the card must have a scope_doc
	// with a TLA+ section AND a tla-check gate must have already passed.
	ErrSddTlaPreconditionNotMet = errors.New("kanban: sdd-tla gate requires scope_doc present and tla-check gate passed")

	// ErrEpicAdversarialGateRefuted is returned when kanban.epic-complete is
	// blocked because the CD-EPIC-ADVERSARIAL-GATE antagonist pass explicitly
	// refuted the epic's produced artifacts against its declared Sprint.Invariants
	// (an indeterminate verdict is fail-open and never produces this error).
	ErrEpicAdversarialGateRefuted = errors.New("kanban: epic adversarial gate refuted the epic's produced artifacts against its declared invariants")

	// ErrReviewGateStale is returned when a card is moved to review but one or
	// more workspace artifacts (domainmap, RAG index, vault scope doc) are stale
	// relative to the card's doing start time.
	ErrReviewGateStale = errors.New("kanban: review gate: stale artifacts — run domainmap + RAG index + update vault doc before review")

	// ErrSprintAlreadyExists is returned by SprintService.Fork when a supplied
	// clone or emergency sprint ID already names an existing sprint.
	ErrSprintAlreadyExists = errors.New("kanban: sprint already exists")

	// ErrEmptyInvariant is returned when adding an empty-string invariant to a
	// sprint — a blank constraint carries no information and is rejected.
	ErrEmptyInvariant = errors.New("kanban: invariant must not be empty")
)
