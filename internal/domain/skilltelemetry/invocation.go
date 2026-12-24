// Package skilltelemetry models skill-invocation telemetry: which skill ran,
// in which workspace/card/cardtask context, and what its eventual outcome
// was. It is the domain half of EP-SKILL-USAGE-FEEDBACK — the MCP-facing
// reporting surface (CD-SKILLTELEMETRY-MCP-REPORT) is a separate, dependent
// card and is NOT part of this package.
package skilltelemetry

import "time"

// Outcome is the terminal (or still-pending) result of a recorded skill
// invocation.
type Outcome string

const (
	// OutcomeSuccess means a downstream hook observed the associated
	// card/cardtask work succeed (e.g. a cardtask validated, or a card
	// acceptance criterion was met).
	OutcomeSuccess Outcome = "success"
	// OutcomeFailure means a downstream hook observed the associated
	// card/cardtask work fail (e.g. a cardtask validation was rejected).
	OutcomeFailure Outcome = "failure"
	// OutcomeUnknown is the initial state of every recorded invocation. An
	// invocation with no CardID/CardTaskID legitimately stays Unknown
	// forever — that is not an error, just an invocation nothing ever
	// resolves.
	OutcomeUnknown Outcome = "unknown"
)

// Valid reports whether o is one of the recognised Outcome values.
func (o Outcome) Valid() bool {
	switch o {
	case OutcomeSuccess, OutcomeFailure, OutcomeUnknown:
		return true
	}
	return false
}

// Invocation records a single skill invocation and its eventual outcome.
//
// CardID and CardTaskID are both optional (empty string) — a skill can run
// outside any card/cardtask context (e.g. ad-hoc exploration). Such an
// invocation is legitimate and is never resolved by the card/cardtask
// hooks; it simply stays Outcome=OutcomeUnknown, which callers must treat as
// a normal, non-error terminal state for reporting purposes.
type Invocation struct {
	ID          string
	WorkspaceID string
	SkillName   string
	CardID      string
	CardTaskID  string
	InvokedAt   time.Time
	Outcome     Outcome
	// ResolvedAt is nil until a hook (or a direct ResolveOutcome call)
	// settles the invocation's Outcome away from OutcomeUnknown.
	ResolvedAt *time.Time
}

// Clock is the port through which the application layer supplies wall-clock
// time. The domain never reads the system clock directly — same pattern as
// kanban.Clock/deploy.Clock; adapters inject a real clock at the composition
// root and a fixed clock in tests.
type Clock interface {
	Now() time.Time
}

// SkillEfficacy aggregates invocation outcomes for a single skill within a
// time window — the shape returned by Store.EfficacyReport and surfaced by
// the skilltelemetry_efficacy-report MCP tool (CD-SKILLTELEMETRY-MCP-REPORT).
// SuccessRate = Success / (Success + Failure); invocations still
// Outcome=OutcomeUnknown count toward Total but are excluded from the
// denominator since they have no verdict yet. SuccessRate is 0 when nothing
// in the window has resolved (Success+Failure == 0).
type SkillEfficacy struct {
	SkillName   string
	Total       int
	Success     int
	Failure     int
	SuccessRate float64
}
