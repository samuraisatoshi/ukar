package iac

// domainTransitions is the canonical DomainStatus finite-state machine.
// It maps each status to the set of statuses reachable in a single transition.
// The table is the single source of truth for CanApply and AllowedFrom and is
// intentionally declared as an unexported package var so tests can assert its
// shape.
//
// Transition rules:
//   - planned → applied | failed
//   - applied → drifted | applied  (re-apply is idempotent)
//   - drifted → applied | failed
//   - failed  → applied            (retry)
var domainTransitions = map[DomainStatus][]DomainStatus{
	DomainStatusPlanned: {DomainStatusApplied, DomainStatusFailed},
	DomainStatusApplied: {DomainStatusDrifted, DomainStatusApplied},
	DomainStatusDrifted: {DomainStatusApplied, DomainStatusFailed},
	DomainStatusFailed:  {DomainStatusApplied},
}

// CanApply reports whether a single transition from → to is permitted by the
// domain FSM. It returns false when either status is unrecognised.
func CanApply(from, to DomainStatus) bool {
	if !from.Valid() || !to.Valid() {
		return false
	}
	for _, s := range domainTransitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// AllowedFrom returns the domain statuses reachable from `from` in a single
// transition. The returned slice is a fresh copy the caller may mutate freely.
// An unknown status yields an empty slice.
func AllowedFrom(from DomainStatus) []DomainStatus {
	src := domainTransitions[from]
	out := make([]DomainStatus, len(src))
	copy(out, src)
	return out
}
