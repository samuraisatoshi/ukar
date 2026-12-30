package kanban

import "errors"

// Construction and pre-condition sentinel errors. Callers compare with
// errors.Is. Port/repository-level sentinels are declared alongside the ports
// (see ports.go).
var (
	// ErrEmptyCardID is returned when a card or gate is constructed without an
	// identifier.
	ErrEmptyCardID = errors.New("kanban: card ID must not be empty")

	// ErrEmptyTitle is returned when a card or epic is constructed without a
	// title.
	ErrEmptyTitle = errors.New("kanban: title must not be empty")

	// ErrInvalidPriority is returned when a card or epic is constructed with an
	// unrecognised priority.
	ErrInvalidPriority = errors.New("kanban: invalid priority")

	// ErrEmptySprintID is returned when a sprint is constructed without an
	// identifier.
	ErrEmptySprintID = errors.New("kanban: sprint ID must not be empty")

	// ErrEmptyEpicID is returned when an epic is constructed without an
	// identifier.
	ErrEmptyEpicID = errors.New("kanban: epic ID must not be empty")

	// ErrEmptyName is returned when a sprint is constructed without a name.
	ErrEmptyName = errors.New("kanban: name must not be empty")

	// ErrInvalidVelocity is returned when a sprint is constructed with a
	// negative planned velocity.
	ErrInvalidVelocity = errors.New("kanban: velocity must not be negative")

	// ErrEmptyGate is returned when a gate is constructed without a phase or
	// name.
	ErrEmptyGate = errors.New("kanban: gate phase and name must not be empty")

	// ErrNotGroomed is returned when a card lacks the minimum number of
	// acceptance criteria, or lacks both a scope doc and a sufficiently rich
	// description, required to leave grooming (CD-GROOMING-GATE-SCOPE-OPTIONAL:
	// a scope doc is no longer the only way to satisfy this gate).
	ErrNotGroomed = errors.New("kanban: card is not groomed (needs >= 2 criteria; enrich the card description (>= 280 chars) or attach a scope doc justified by the vault-ssot-policy)")

	// ErrNoSprint is returned when a card would enter doing without a sprint
	// assignment.
	ErrNoSprint = errors.New("kanban: card must be assigned to a sprint before doing")

	// ErrNoAgent is returned when a card would enter doing without an assigned
	// agent.
	ErrNoAgent = errors.New("kanban: card must have an assigned agent before doing")

	// ErrNoCardTasks is returned when a card would enter doing without any
	// decomposed card-tasks. Use cardtask_decompose to break the card into tasks.
	ErrNoCardTasks = errors.New("kanban: card must have at least 1 task before doing — run cardtask_decompose to decompose")

	// ErrSprintNotActive is returned when a card would enter doing but its
	// assigned sprint is not in active status. Use /scrum-master plan to activate.
	ErrSprintNotActive = errors.New("kanban: card sprint must be active before doing — use /scrum-master plan to activate sprint")

	// ErrSprintGoalRequired is returned when a sprint would be activated without
	// a value delivery goal.
	ErrSprintGoalRequired = errors.New("kanban: sprint must have a value delivery goal before activation")

	// ErrSprintFrozen is returned when a card is assigned directly to an active
	// sprint. Active sprints have frozen scope; use kanban.sprint-swap instead.
	ErrSprintFrozen = errors.New("kanban: sprint scope is frozen — use kanban.sprint-swap to exchange cards in an active sprint")

	// ErrCollision is returned by a WorkspaceReassigner when an entity being
	// moved already exists in the target workspace under the same id. With the
	// composite PK (id, workspace_id) the bare UPDATE would raise a Postgres
	// unique_violation (23505); callers map this sentinel to HTTP 409 Conflict
	// instead of an opaque 500 (CD-747).
	ErrCollision = errors.New("kanban: id already exists in target workspace")

	// ErrCardAlreadyExists is returned by CardService.Create when the caller
	// passes an id that already identifies a card in this workspace. Without
	// this check, SaveCard's upsert (ON CONFLICT DO UPDATE) would silently
	// overwrite the existing card's title, description, status, priority,
	// epic/sprint/agent assignment, and criteria.
	ErrCardAlreadyExists = errors.New("kanban: card already exists")

	// ErrCardNotInSprint is returned by SprintService.Swap when the card being
	// removed is not currently assigned to the sprint the caller named.
	ErrCardNotInSprint = errors.New("kanban: card is not assigned to this sprint")

	// ErrOntologyGateBlocked is returned when moving a card to review or done while
	// declared critical business rules or invariants remain planned, drifted, or
	// fail conformance verification.
	ErrOntologyGateBlocked = errors.New("kanban: ontology completeness gate blocked")
)
