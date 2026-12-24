// Package kanban defines the domain model for the kanban/workflow bounded
// context: cards, sprints, epics, the board, quality gates, and the pure
// governance finite-state machine that constrains card transitions.
//
// Layering rule: this package is stdlib-only and MUST NOT import internal/infra
// or internal/app. Ports (interfaces) are declared here; implementations live
// in the infra/app layers and are wired at the composition root. The domain
// never calls time.Now — timestamps are supplied by the application layer
// through the Clock port.
package kanban

// CardStatus is the lifecycle column a card occupies on the board. The set and
// ordering mirror the legacy UKAR pipeline.
type CardStatus string

const (
	// StatusBacklog is the initial, ungroomed state.
	StatusBacklog CardStatus = "backlog"
	// StatusGrooming means the card is having its spec and acceptance criteria
	// defined.
	StatusGrooming CardStatus = "grooming"
	// StatusReady means grooming is complete and the card may enter work.
	StatusReady CardStatus = "ready"
	// StatusDoing means active development is underway (WIP-limited).
	StatusDoing CardStatus = "doing"
	// StatusReview means the work is awaiting code review.
	StatusReview CardStatus = "review"
	// StatusBlocked means the card cannot progress until a blocker clears.
	StatusBlocked CardStatus = "blocked"
	// StatusTested means review passed and verification/tests are complete.
	StatusTested CardStatus = "tested"
	// StatusDone is the terminal success state.
	StatusDone CardStatus = "done"
	// StatusDiscarded is the terminal abandoned state.
	StatusDiscarded CardStatus = "discarded"
)

// Valid reports whether s is one of the recognised card statuses.
func (s CardStatus) Valid() bool {
	switch s {
	case StatusBacklog, StatusGrooming, StatusReady, StatusDoing,
		StatusReview, StatusBlocked, StatusTested, StatusDone, StatusDiscarded:
		return true
	default:
		return false
	}
}

// Priority ranks a card's relative urgency.
type Priority string

const (
	// PriorityLow is the lowest urgency.
	PriorityLow Priority = "low"
	// PriorityMedium is the default urgency.
	PriorityMedium Priority = "medium"
	// PriorityHigh is elevated urgency.
	PriorityHigh Priority = "high"
	// PriorityCritical is the highest urgency.
	PriorityCritical Priority = "critical"
)

// Valid reports whether p is one of the recognised priorities.
func (p Priority) Valid() bool {
	switch p {
	case PriorityLow, PriorityMedium, PriorityHigh, PriorityCritical:
		return true
	default:
		return false
	}
}

// GitPhase tracks where a card sits in the git/PR workflow. It is advisory
// metadata used by governance to gate the move into done.
type GitPhase string

const (
	// GitPhaseNone means no git activity is recorded for the card.
	GitPhaseNone GitPhase = "none"
	// GitPhaseBranched means a feature branch was created.
	GitPhaseBranched GitPhase = "branched"
	// GitPhasePushed means commits were pushed to the remote.
	GitPhasePushed GitPhase = "pushed"
	// GitPhasePROpen means a pull request is open.
	GitPhasePROpen GitPhase = "pr-open"
	// GitPhasePRMerged means the pull request was merged.
	GitPhasePRMerged GitPhase = "pr-merged"
)

// Valid reports whether g is one of the recognised git phases.
func (g GitPhase) Valid() bool {
	switch g {
	case GitPhaseNone, GitPhaseBranched, GitPhasePushed,
		GitPhasePROpen, GitPhasePRMerged:
		return true
	default:
		return false
	}
}

// EpicStatus is the lifecycle state of an epic. The pending_approval state is
// terminal for the agent: only a human actor may move it to done.
type EpicStatus string

const (
	// EpicBacklog is the initial state.
	EpicBacklog EpicStatus = "backlog"
	// EpicInProgress means the epic is actively being worked. At most one epic
	// per workspace may hold this state (governance rule G-1).
	EpicInProgress EpicStatus = "in_progress"
	// EpicPendingApproval means all cards are complete and the epic awaits a
	// human approval decision.
	EpicPendingApproval EpicStatus = "pending_approval"
	// EpicDone is the terminal, human-approved state.
	EpicDone EpicStatus = "done"
)

// Valid reports whether e is one of the recognised epic statuses.
func (e EpicStatus) Valid() bool {
	switch e {
	case EpicBacklog, EpicInProgress, EpicPendingApproval, EpicDone:
		return true
	default:
		return false
	}
}

// SprintStatus is the lifecycle state of a sprint.
type SprintStatus string

const (
	// SprintPlanning means the sprint is being assembled; cards may be added.
	SprintPlanning SprintStatus = "planning"
	// SprintActive means the sprint has started and accepts work in doing.
	SprintActive SprintStatus = "active"
	// SprintClosed is the terminal state; velocity is finalised.
	SprintClosed SprintStatus = "closed"
	// SprintCancelled is the terminal abandoned state; the sprint was
	// discarded before or during execution.
	SprintCancelled SprintStatus = "cancelled"
)

// Valid reports whether s is one of the recognised sprint statuses.
func (s SprintStatus) Valid() bool {
	switch s {
	case SprintPlanning, SprintActive, SprintClosed, SprintCancelled:
		return true
	default:
		return false
	}
}

// GateStatus is the outcome of a quality gate evaluation.
type GateStatus string

const (
	// GatePending means the gate has not yet been evaluated.
	GatePending GateStatus = "pending"
	// GatePassed means the gate's evidence was accepted.
	GatePassed GateStatus = "passed"
	// GateFailed means the gate's evidence was rejected.
	GateFailed GateStatus = "failed"
	// GateSkipped means the gate was explicitly waived with justification.
	GateSkipped GateStatus = "skipped"
)

// Valid reports whether g is one of the recognised gate statuses.
func (g GateStatus) Valid() bool {
	switch g {
	case GatePending, GatePassed, GateFailed, GateSkipped:
		return true
	default:
		return false
	}
}
