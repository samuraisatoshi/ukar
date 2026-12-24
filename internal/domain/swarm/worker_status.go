package swarm

import (
	"errors"
	"fmt"
	"strings"
)

// Sentinel errors returned by swarm services and repositories.
var (
	// ErrWorkerNotFound is returned when an operation targets a worker that does
	// not have an active worktree (e.g. Release on an unknown workerID).
	ErrWorkerNotFound = errors.New("swarm: worker not found")

	// ErrWorkerAlreadyExists is returned when Provision is called for a workerID
	// that already holds an active worktree.
	ErrWorkerAlreadyExists = errors.New("swarm: worker already exists")
)

// SwarmWorkerStatus represents the lifecycle state of a swarm worker.
type SwarmWorkerStatus string

const (
	StatusIdle    SwarmWorkerStatus = "idle"
	StatusActive  SwarmWorkerStatus = "active"
	StatusBlocked SwarmWorkerStatus = "blocked"
	StatusDone    SwarmWorkerStatus = "done"
	StatusError   SwarmWorkerStatus = "error"
)

// Valid reports whether the status is a known value.
func (s SwarmWorkerStatus) Valid() bool {
	switch s {
	case StatusIdle, StatusActive, StatusBlocked, StatusDone, StatusError:
		return true
	}
	return false
}

// IsTerminal reports whether the status accepts no further transitions.
func (s SwarmWorkerStatus) IsTerminal() bool {
	return s == StatusDone || s == StatusError
}

// swarmTransitions is the canonical FSM table.
// Terminal states map to an empty slice.
var swarmTransitions = map[SwarmWorkerStatus][]SwarmWorkerStatus{
	StatusIdle:    {StatusActive},
	StatusActive:  {StatusIdle, StatusBlocked, StatusDone, StatusError},
	StatusBlocked: {StatusActive, StatusError},
	StatusDone:    {},
	StatusError:   {},
}

// ─── Value Objects ────────────────────────────────────────────────────────────

// WorkerID is a non-empty string identifying a swarm worker.
type WorkerID struct{ v string }

// NewWorkerID constructs a WorkerID, returning an error if value is empty.
func NewWorkerID(v string) (WorkerID, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return WorkerID{}, errors.New("swarm: WorkerID must not be empty")
	}
	return WorkerID{v: v}, nil
}

// String returns the underlying identifier.
func (w WorkerID) String() string { return w.v }

// CardRef is an optional reference to a kanban card ID.
type CardRef struct{ v string }

// NewCardRef wraps an optional card ID string.
func NewCardRef(v string) CardRef { return CardRef{v: v} }

// String returns the card ID, which may be empty.
func (c CardRef) String() string { return c.v }

// Empty reports whether no card is referenced.
func (c CardRef) Empty() bool { return c.v == "" }

const maxActivityTail = 240

// WorkerActivity captures a sanitized tail of worker output at a point in time.
type WorkerActivity struct {
	Tail string
	At   int64 // epoch ms
}

// NewWorkerActivity builds a WorkerActivity, truncating tail to 240 chars.
// The caller must ensure no secrets appear in the tail before construction.
func NewWorkerActivity(tail string, atMs int64) WorkerActivity {
	if len(tail) > maxActivityTail {
		tail = tail[len(tail)-maxActivityTail:]
	}
	return WorkerActivity{Tail: tail, At: atMs}
}

// ─── SwarmEvent ───────────────────────────────────────────────────────────────

// EventKind identifies which variant of SwarmEvent is carried.
type EventKind string

const (
	EventWorkerStarted    EventKind = "worker-started"
	EventWorkerProgressed EventKind = "worker-progressed"
	EventWorkerIdled      EventKind = "worker-idled"
	EventWorkerBlocked    EventKind = "worker-blocked"
	EventWorkerCompleted  EventKind = "worker-completed"
	EventWorkerFailed     EventKind = "worker-failed"
)

// SwarmEvent is the discriminated union for all worker lifecycle events.
// Only the payload field matching Kind is populated.
type SwarmEvent struct {
	ID       string
	WorkerID WorkerID
	// RunID groups workers spawned together as one logical swarm run
	// (CD-SWARM-RUN-AGGREGATE). Caller-supplied like WorkerID — the domain
	// only requires non-empty, not global uniqueness; callers are expected to
	// generate a fresh value (e.g. a UUID) per run and reuse it across every
	// StartWorker/CompleteWorker/FailWorker call for that run's workers.
	RunID string
	At    int64 // epoch ms
	Kind  EventKind

	// Payload variants — at most one is set per event.
	CardRef  CardRef        // worker-started, worker-completed
	Activity WorkerActivity // worker-progressed
	Reason   string         // worker-blocked
	Err      string         // worker-failed
}

// ─── State machine ────────────────────────────────────────────────────────────

// expectedTransition maps each event kind to the target status it drives.
var expectedTransition = map[EventKind]SwarmWorkerStatus{
	EventWorkerStarted:    StatusActive,
	EventWorkerProgressed: StatusActive,
	EventWorkerIdled:      StatusIdle,
	EventWorkerBlocked:    StatusBlocked,
	EventWorkerCompleted:  StatusDone,
	EventWorkerFailed:     StatusError,
}

// ApplySwarmEvent transitions status according to event. It returns an error
// when the transition is not allowed by the FSM or the current status is
// terminal.
func ApplySwarmEvent(status SwarmWorkerStatus, event SwarmEvent) (SwarmWorkerStatus, error) {
	if !status.Valid() {
		return status, fmt.Errorf("swarm: unknown status %q", status)
	}
	if status.IsTerminal() {
		return status, fmt.Errorf("swarm: status %q is terminal — no further transitions allowed", status)
	}

	target, ok := expectedTransition[event.Kind]
	if !ok {
		return status, fmt.Errorf("swarm: unknown event kind %q", event.Kind)
	}

	allowed := swarmTransitions[status]
	for _, s := range allowed {
		if s == target {
			return target, nil
		}
	}
	return status, fmt.Errorf("swarm: transition %q → %q not allowed (via event %q)", status, target, event.Kind)
}
