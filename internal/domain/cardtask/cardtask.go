package cardtask

import "time"

// TaskStatus is the lifecycle state of a CardTask in the decompose→dispatch→
// validate→integrate pipeline (RF-15, RF-16, RF-17).
type TaskStatus string

const (
	// StatusDraft is the initial state after decomposition; the contract is
	// being formed and the task has not yet been queued for dispatch.
	StatusDraft TaskStatus = "draft"
	// StatusReady means the contract is complete and the task may be dispatched
	// to a teammate.
	StatusReady TaskStatus = "ready"
	// StatusDoing means a teammate worktree has been provisioned and work is
	// in progress.
	StatusDoing TaskStatus = "doing"
	// StatusValidated means the teammate's delivery has passed the Task→Card
	// validation gate (RF-17) and is eligible for integration.
	StatusValidated TaskStatus = "validated"
	// StatusIntegrated means the task output has been merged into the Card's
	// branch; it is a terminal state.
	StatusIntegrated TaskStatus = "integrated"
	// StatusDiscarded means the task was abandoned or superseded before
	// delivery — a terminal state, distinct from StatusIntegrated. Reachable
	// from draft, ready, or doing (not from validated/integrated: a delivery
	// that already passed or completed should be reconciled some other way,
	// not silently dropped). Always carries a reason (CardTask.DiscardedReason)
	// so the audit trail explains why, since the row is never deleted.
	StatusDiscarded TaskStatus = "discarded"
)

// taskTransitions is the canonical CardTask FSM. Terminal states map to nil.
var taskTransitions = map[TaskStatus][]TaskStatus{
	StatusDraft:      {StatusReady, StatusDiscarded},
	StatusReady:      {StatusDoing, StatusDraft, StatusDiscarded},
	StatusDoing:      {StatusValidated, StatusReady, StatusDiscarded},
	StatusValidated:  {StatusIntegrated, StatusDoing},
	StatusIntegrated: nil,
	StatusDiscarded:  nil,
}

// CanTransition reports whether moving from -> to is permitted by the FSM.
func CanTransition(from, to TaskStatus) bool {
	for _, s := range taskTransitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// IsTerminal reports whether a TaskStatus has no outgoing transitions.
func IsTerminal(s TaskStatus) bool {
	return taskTransitions[s] == nil
}

// CardTask is the aggregate root of the cardtask bounded context. It models
// one atomic unit of work decomposed from a parent Card and delivered to a
// teammate with minimal context (RF-15, RF-16, RF-17).
//
// JSON tags use snake_case — the convention for all UKAR domain entities
// serialised to wire (CD-715). Persistence is column-scanned (not JSONB),
// so tags only affect HTTP responses.
type CardTask struct {
	// ID is the stable identifier (e.g. "CT-001").
	ID string `json:"id"`
	// CardID is the parent Card's identifier — mandatory for traceability.
	CardID string `json:"card_id"`
	// Contract is the immutable specification delivered to the teammate.
	Contract TaskContract `json:"contract"`
	// Status is the current FSM state.
	Status TaskStatus `json:"status"`
	// WorktreePath is the filesystem path of the provisioned git worktree,
	// non-empty while Status is doing.
	WorktreePath string `json:"worktree_path,omitempty"`
	// ValidationReport is populated by the Task→Card validation gate (RF-17).
	// It is non-empty when Status is validated or when validation was rejected.
	ValidationReport string `json:"validation_report,omitempty"`
	// CreatedAt is the creation timestamp, supplied by the application layer.
	CreatedAt time.Time `json:"created_at"`
	// StartedAt is when the task entered doing (zero if not yet started).
	StartedAt time.Time `json:"started_at"`
	// ValidatedAt is when the task passed the validation gate (zero if not yet
	// validated).
	ValidatedAt time.Time `json:"validated_at"`
	// DiscardedReason explains why the task was abandoned/superseded — always
	// non-empty when Status is discarded (CD-CARDTASK-DISCARDED-STATE). The
	// row is never deleted, so this is the audit trail.
	DiscardedReason string `json:"discarded_reason,omitempty"`
	// DiscardedAt is when the task entered StatusDiscarded (zero otherwise).
	DiscardedAt time.Time `json:"discarded_at,omitempty"`
	// ConsecutiveFailures tracks rejected validation attempts in a row (CD-SWARM-06).
	ConsecutiveFailures int `json:"consecutive_failures,omitempty"`
	// PremiseCheckRequired locks retries once consecutive failures reach PremiseGateThreshold.
	PremiseCheckRequired bool `json:"premise_check_required,omitempty"`
	// ActivePremiseID identifies the root premise currently under execution.
	ActivePremiseID string `json:"active_premise_id,omitempty"`
	// FailedPremiseID records the premise ID locked after consecutive failures.
	FailedPremiseID string `json:"failed_premise_id,omitempty"`
}

// NewCardTask constructs a CardTask in StatusDraft, validating mandatory fields.
// createdAt is provided by the caller — the domain does not read the clock.
func NewCardTask(id string, contract TaskContract, createdAt time.Time) (CardTask, error) {
	if id == "" {
		return CardTask{}, ErrEmptyTaskID
	}
	if contract.CardID == "" {
		return CardTask{}, ErrEmptyCardID
	}
	if contract.CardSummary == "" {
		return CardTask{}, ErrEmptyCardSummary
	}
	return CardTask{
		ID:        id,
		CardID:    contract.CardID,
		Contract:  contract,
		Status:    StatusDraft,
		CreatedAt: createdAt,
	}, nil
}

// Transition moves the CardTask to next, returning ErrInvalidTransition when
// the move is not allowed by the FSM. The caller is responsible for supplying
// any required side-effect timestamps (e.g. StartedAt, ValidatedAt).
// StatusDiscarded is rejected here — use Discard, which enforces the
// mandatory reason (CD-CARDTASK-DISCARDED-STATE).
func (t *CardTask) Transition(next TaskStatus) error {
	if next == StatusDiscarded {
		return ErrInvalidTransition
	}
	if !CanTransition(t.Status, next) {
		return ErrInvalidTransition
	}
	t.Status = next
	return nil
}

// Discard moves the CardTask to the terminal StatusDiscarded, recording why
// and when (CD-CARDTASK-DISCARDED-STATE). reason must be non-empty — the row
// is never deleted, so this is the only record of why the work was dropped.
// Returns ErrInvalidTransition from validated/integrated (a delivery that
// already passed or completed is reconciled some other way, not discarded).
func (t *CardTask) Discard(reason string, discardedAt time.Time) error {
	if reason == "" {
		return ErrEmptyDiscardReason
	}
	if !CanTransition(t.Status, StatusDiscarded) {
		return ErrInvalidTransition
	}
	t.Status = StatusDiscarded
	t.DiscardedReason = reason
	t.DiscardedAt = discardedAt
	return nil
}
