package kanban

import "time"

// Sprint groups cards into a fixed time-box and tracks planned vs. actual
// velocity. Lifecycle: planning -> active -> closed.
type Sprint struct {
	// ID is the stable identifier (e.g. "SP-005").
	ID string `json:"id"`
	// Name is the human-readable sprint name.
	Name string `json:"name"`
	// Goal describes the sprint's objective.
	Goal string `json:"goal"`
	// Status is the current lifecycle state.
	Status SprintStatus `json:"status"`
	// VelocityPlanned is the points target set at creation.
	VelocityPlanned int `json:"velocity_planned"`
	// VelocityActual is the points completed, finalised at close.
	VelocityActual int `json:"velocity_actual"`
	// CreatedAt is the creation timestamp (supplied by the caller).
	CreatedAt time.Time `json:"created_at"`
	// StartedAt is when the sprint was activated (zero until active).
	StartedAt time.Time `json:"started_at"`
	// ClosedAt is when the sprint was closed (zero until closed).
	ClosedAt time.Time `json:"closed_at"`
	// DependsOn lists sprint IDs that must reach closed before this sprint's
	// cards may leave ready — the implicit dependency-by-value-delivery edge
	// for cards that declare no explicit Card.DependsOn (CD-SPRINT-VALUE-BINDING).
	DependsOn []string `json:"depends_on,omitempty"`
	// Invariants is an ordered list of durable business/operational constraints
	// that apply to every card in this sprint (e.g. "must generalize across
	// industry segments X/Y/Z") — never injected raw into a teammate prompt;
	// consumed by the epic-level adversarial gate and the agent-context
	// resource view (EP-AGENT-PROFILE-HIERARCHY). Order is preserved.
	Invariants []string `json:"invariants,omitempty"`
}

// NewSprint constructs a validated Sprint in the planning state.
//
// Validation rules:
//   - id and name must be non-empty (ErrEmptySprintID / ErrEmptyName).
//   - velocityPlanned must not be negative (ErrInvalidVelocity).
func NewSprint(id, name, goal string, velocityPlanned int, createdAt time.Time) (Sprint, error) {
	if id == "" {
		return Sprint{}, ErrEmptySprintID
	}
	if name == "" {
		return Sprint{}, ErrEmptyName
	}
	if velocityPlanned < 0 {
		return Sprint{}, ErrInvalidVelocity
	}

	return Sprint{
		ID:              id,
		Name:            name,
		Goal:            goal,
		Status:          SprintPlanning,
		VelocityPlanned: velocityPlanned,
		CreatedAt:       createdAt,
	}, nil
}

// CanActivate reports whether the sprint may transition to active (status
// check only; call Validate to enforce goal requirement).
func (s Sprint) CanActivate() bool {
	return s.Status == SprintPlanning
}

// Validate checks pre-activation invariants beyond the status transition.
// Returns ErrSprintGoalRequired when the sprint has no value delivery goal.
func (s Sprint) Validate() error {
	if s.Goal == "" {
		return ErrSprintGoalRequired
	}
	return nil
}

// CanClose reports whether the sprint may transition to closed.
func (s Sprint) CanClose() bool {
	return s.Status == SprintActive
}

// CanCancel reports whether the sprint may be cancelled. Both planning and
// active sprints may be cancelled; closed/cancelled sprints may not.
func (s Sprint) CanCancel() bool {
	return s.Status == SprintPlanning || s.Status == SprintActive
}
