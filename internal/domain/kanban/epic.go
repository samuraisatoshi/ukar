package kanban

import "time"

// Epic groups cards into a feature-level deliverable. Lifecycle:
// backlog -> in_progress -> pending_approval -> done. The transition to done is
// reserved for a human actor (see EpicService.Approve in the app layer); the
// domain only validates the shape of the transition.
type Epic struct {
	// ID is the stable identifier (e.g. "EP-001").
	ID string `json:"id"`
	// Title is the human-readable epic name.
	Title string `json:"title"`
	// Description summarises the epic's scope.
	Description string `json:"description"`
	// Status is the current lifecycle state.
	Status EpicStatus `json:"status"`
	// Priority ranks relative urgency.
	Priority Priority `json:"priority"`
	// ReleaseTag optionally associates the epic with a release.
	ReleaseTag string `json:"release_tag"`
	// CreatedAt is the creation timestamp (supplied by the caller).
	CreatedAt time.Time `json:"created_at"`
	// StartedAt is when the epic entered in_progress (zero until started).
	StartedAt time.Time `json:"started_at"`
	// ApprovedAt is when a human approved the epic (zero until approved).
	ApprovedAt time.Time `json:"approved_at"`
	// Metadata holds extensible key-value pairs stored as JSONB; never nil.
	Metadata map[string]string `json:"metadata"`
}

// NewEpic constructs a validated Epic in the backlog state.
//
// Validation rules:
//   - id and title must be non-empty (ErrEmptyEpicID / ErrEmptyTitle).
//   - priority must be a recognised value (ErrInvalidPriority).
func NewEpic(id, title, description string, priority Priority, createdAt time.Time) (Epic, error) {
	if id == "" {
		return Epic{}, ErrEmptyEpicID
	}
	if title == "" {
		return Epic{}, ErrEmptyTitle
	}
	if !priority.Valid() {
		return Epic{}, ErrInvalidPriority
	}

	return Epic{
		ID:          id,
		Title:       title,
		Description: description,
		Status:      EpicBacklog,
		Priority:    priority,
		CreatedAt:   createdAt,
	}, nil
}

// CanStart reports whether the epic may transition to in_progress. The
// caller-enforced G-1 invariant (at most one in_progress epic per workspace) is
// checked in the application layer, not here.
func (e Epic) CanStart() bool {
	return e.Status == EpicBacklog
}

// CanComplete reports whether the epic may transition to pending_approval.
func (e Epic) CanComplete() bool {
	return e.Status == EpicInProgress
}

// CanApprove reports whether the epic may transition to done. The human-actor
// requirement is enforced by the application layer.
func (e Epic) CanApprove() bool {
	return e.Status == EpicPendingApproval
}

// CanPause reports whether the epic may transition back to backlog without
// completing or discarding it (releasing the G-1 in_progress slot).
func (e Epic) CanPause() bool {
	return e.Status == EpicInProgress
}
