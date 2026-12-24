package kanban

import "time"

// Criterion is a single acceptance criterion attached to a card. A card needs
// at least MinCriteria criteria before it may leave grooming.
type Criterion struct {
	// Description is the human-readable acceptance statement.
	Description string
	// Met reports whether the criterion has been satisfied.
	Met bool
	// RuleID optionally links this criterion to a business rule or invariant.
	RuleID string `json:",omitempty"`
}

// MinCriteria is the minimum number of acceptance criteria a card must declare
// before grooming can complete.
const MinCriteria = 2

// groomedDescriptionMinChars is the minimum Description length that may
// substitute for a linked scope doc when leaving grooming. A rich-enough
// description carries the same context a scope doc would (vault-ssot-policy:
// scope docs are not mandatory when the card body already documents intent),
// so the scope doc is optional once the description clears this bar
// (CD-GROOMING-GATE-SCOPE-OPTIONAL).
const groomedDescriptionMinChars = 280

// CardOrigin classifies how a card entered its sprint (CD-SPRINT-VALUE-BINDING):
// OriginPlanned via the normal pre-activation AssignSprint path, OriginEmergent
// via Swap (the only path that injects a card into an already-active sprint).
type CardOrigin string

const (
	OriginPlanned  CardOrigin = "planned"
	OriginEmergent CardOrigin = "emergent"
)

// Card is the aggregate root of the kanban context. It models a single unit of
// executable work moving through the board's lifecycle.
//
// The struct carries no behaviour that depends on wall-clock time; timestamps
// are assigned by the application layer via the Clock port and stored here as
// plain values.
type Card struct {
	// ID is the stable identifier (e.g. "CD-038").
	ID string
	// WorkspaceID is the workspace this card belongs to; mandatory for persistence.
	WorkspaceID string
	// Title is the short human-readable name.
	Title string
	// Description is normally a single vault wikilink to the scope document.
	Description string
	// Status is the current lifecycle column.
	Status CardStatus
	// Priority ranks relative urgency.
	Priority Priority
	// EpicID optionally groups the card under an epic (empty if none).
	EpicID string
	// SprintID optionally assigns the card to a sprint (empty if none).
	SprintID string
	// Agent is the free-form identifier of the assigned worker (empty if none).
	Agent string
	// ScopeDoc is the vault-relative path to the scope document.
	ScopeDoc string
	// GitPhase tracks the card's position in the git/PR workflow.
	GitPhase GitPhase
	// Branch is the feature branch name associated with the card (may be empty).
	Branch string
	// Criteria are the acceptance criteria; grooming requires >= MinCriteria.
	Criteria []Criterion
	// DependsOn lists card IDs that must reach done before this card may start.
	DependsOn []string
	// Blocks lists card IDs that this card is blocking.
	Blocks []string
	// CreatedAt is the creation timestamp, supplied by the application layer.
	CreatedAt time.Time
	// StartedAt is when the card entered doing (zero if not yet started).
	StartedAt time.Time
	// DoneAt is when the card entered done (zero if not yet done). CD-729: the
	// authoritative work-completion timestamp persisted for sprint metrics.
	DoneAt time.Time
	// GateTasks are the quality-gate tasks attached to the card, scoped by phase.
	GateTasks []GateTask
	// GitState records the git lifecycle timestamps for the card.
	GitState GitStateSnapshot
	// ActualTokens is the accumulated token spend recorded for the card.
	ActualTokens int
	// EstimatedTokens is the story-point-derived token estimate.
	EstimatedTokens int
	// PipelineID links the card to a pipeline run (empty if none).
	PipelineID string
	// TargetWorkspaceID names a cross-workspace deployment target (empty if none).
	TargetWorkspaceID string
	// Metadata holds extensible key-value pairs stored as JSONB; never nil.
	Metadata map[string]string
	// ReviewIterations counts how many times the card has looped through review.
	ReviewIterations int
	// StatusHistory is the ordered log of status transitions.
	StatusHistory []StatusTransition
	// GroomingCompleted reports whether grooming was explicitly validated.
	GroomingCompleted bool
	// LastTransitionAt is the timestamp of the most recent status change (nil if none).
	LastTransitionAt *time.Time
	// Origin classifies how the card entered its sprint: OriginPlanned (default,
	// pre-activation AssignSprint) or OriginEmergent (injected via Swap into an
	// already-active sprint) — CD-SPRINT-VALUE-BINDING.
	Origin CardOrigin
}

// GateTask is a single quality-gate task attached to a card, scoped to a
// lifecycle phase (e.g. "doing", "review", "tested").
type GateTask struct {
	// Phase is the lifecycle phase the gate applies to.
	Phase string
	// Name is the short gate identifier.
	Name string
	// Description is the human-readable gate requirement.
	Description string
	// AutoVerify reports whether the gate can be checked automatically.
	AutoVerify bool
	// Required reports whether the gate must pass before the phase completes.
	Required bool
}

// GitStateSnapshot captures the git lifecycle timestamps for a card. Each
// pointer is nil until its corresponding event has occurred.
type GitStateSnapshot struct {
	// CommittedAt is when work was first committed (nil if not yet committed).
	CommittedAt *time.Time
	// PushedAt is when commits were pushed to the remote (nil if not pushed).
	PushedAt *time.Time
	// MergedAt is when the pull request was merged (nil if not merged).
	MergedAt *time.Time
}

// StatusTransition records a single status change in a card's history.
type StatusTransition struct {
	// From is the status the card moved out of.
	From CardStatus
	// To is the status the card moved into.
	To CardStatus
	// At is the time the transition occurred.
	At time.Time
	// By identifies the actor that performed the transition.
	By string
}

// NewCard constructs a validated Card in the backlog state.
//
// Validation rules:
//   - id and title must be non-empty (ErrEmptyCardID / ErrEmptyTitle).
//   - priority must be a recognised value (ErrInvalidPriority).
//   - criteria are copied defensively so later mutation of the input slice does
//     not affect the returned card.
//
// createdAt is provided by the caller (the application layer's Clock); the
// domain does not read the system clock.
func NewCard(id, workspaceID, title, description string, priority Priority, createdAt time.Time, criteria []Criterion) (Card, error) {
	if id == "" {
		return Card{}, ErrEmptyCardID
	}
	if title == "" {
		return Card{}, ErrEmptyTitle
	}
	if !priority.Valid() {
		return Card{}, ErrInvalidPriority
	}

	cp := make([]Criterion, len(criteria))
	copy(cp, criteria)

	return Card{
		ID:          id,
		WorkspaceID: workspaceID,
		Title:       title,
		Description: description,
		Status:      StatusBacklog,
		Priority:    priority,
		GitPhase:    GitPhaseNone,
		Criteria:    cp,
		Origin:      OriginPlanned,
		CreatedAt:   createdAt,
	}, nil
}

// IsGroomed reports whether the card satisfies the structural pre-conditions to
// leave grooming: at least MinCriteria criteria, and either a linked scope doc
// or a Description at least groomedDescriptionMinChars long (a rich-enough
// description substitutes for a scope doc — CD-GROOMING-GATE-SCOPE-OPTIONAL).
func (c Card) IsGroomed() bool {
	if len(c.Criteria) < MinCriteria {
		return false
	}
	return c.ScopeDoc != "" || len(c.Description) >= groomedDescriptionMinChars
}

// ReadyForDoing reports whether the card satisfies the pre-conditions to enter
// the doing column: it must be groomed, assigned to a sprint, and have an
// assigned agent. The boolean is paired with the sentinel describing the first
// unmet condition (nil when all are met).
func (c Card) ReadyForDoing() (bool, error) {
	if !c.IsGroomed() {
		return false, ErrNotGroomed
	}
	if c.SprintID == "" {
		return false, ErrNoSprint
	}
	if c.Agent == "" {
		return false, ErrNoAgent
	}
	return true, nil
}

// AllCriteriaMet reports whether every acceptance criterion has been satisfied.
// A card with no criteria returns false — done requires explicit criteria.
func (c Card) AllCriteriaMet() bool {
	if len(c.Criteria) == 0 {
		return false
	}
	for _, cr := range c.Criteria {
		if !cr.Met {
			return false
		}
	}
	return true
}
