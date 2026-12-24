package deploy

// pipelineTransitions is the canonical pipeline-status finite-state machine.
// It maps each status to the set of statuses reachable in a single move.
// Terminal states (rolled_back, cancelled) map to an empty set. The table is
// the single source of truth for CanTransition and AllowedFrom and is
// intentionally declared as an unexported package var so tests can assert its
// shape.
//
// Transition rules:
//   - pending → running
//   - running → promoted | failed | cancelled
//   - promoted → rolled_back
//   - failed → running  (retry)
//   - rolled_back → (terminal)
//   - cancelled → (terminal)
var pipelineTransitions = map[PipelineStatus][]PipelineStatus{
	PipelineStatusPending:    {PipelineStatusRunning},
	PipelineStatusRunning:    {PipelineStatusPromoted, PipelineStatusFailed, PipelineStatusCancelled},
	PipelineStatusPromoted:   {PipelineStatusRolledBack},
	PipelineStatusFailed:     {PipelineStatusRunning},
	PipelineStatusRolledBack: {},
	PipelineStatusCancelled:  {},
}

// AllowedFrom returns the pipeline statuses reachable from `from` in a single
// transition. The returned slice is a fresh copy the caller may mutate freely.
// An unknown status yields an empty slice.
func AllowedFrom(from PipelineStatus) []PipelineStatus {
	src := pipelineTransitions[from]
	out := make([]PipelineStatus, len(src))
	copy(out, src)
	return out
}

// CanTransition reports whether a single transition from → to is permitted by
// the pipeline FSM. It returns false when either status is unrecognised.
func CanTransition(from, to PipelineStatus) bool {
	if !from.Valid() || !to.Valid() {
		return false
	}
	for _, s := range pipelineTransitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// IsPipelineTerminal reports whether a pipeline status has no outgoing
// transitions.
func IsPipelineTerminal(s PipelineStatus) bool {
	targets, ok := pipelineTransitions[s]
	return ok && len(targets) == 0
}
