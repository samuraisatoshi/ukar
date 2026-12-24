package skilltelemetry

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound is returned by Store.Get when no Invocation exists for the
// given id.
var ErrNotFound = errors.New("skilltelemetry: invocation not found")

// Store persists and queries skill-invocation telemetry. Implemented by
// internal/infra/postgres for production and by an in-memory fake in tests.
type Store interface {
	// Save inserts a newly-recorded invocation.
	Save(ctx context.Context, inv Invocation) error
	// Get returns the invocation with the given id, or ErrNotFound.
	Get(ctx context.Context, id string) (Invocation, error)
	// UpdateOutcome settles an invocation's Outcome and ResolvedAt.
	UpdateOutcome(ctx context.Context, id string, outcome Outcome, resolvedAt time.Time) error
	// FindUnresolvedByCardTask returns every Outcome=OutcomeUnknown
	// invocation whose CardTaskID matches cardTaskID. A cardTaskID of ""
	// MUST return no rows — invocations with no cardtask association are
	// never resolved this way.
	FindUnresolvedByCardTask(ctx context.Context, cardTaskID string) ([]Invocation, error)
	// FindUnresolvedByCard returns every Outcome=OutcomeUnknown invocation
	// whose CardID matches cardID. A cardID of "" MUST return no rows —
	// invocations with no card association are never resolved this way.
	FindUnresolvedByCard(ctx context.Context, cardID string) ([]Invocation, error)
	// EfficacyReport aggregates invocation outcomes by SkillName for
	// workspaceID within the half-open window [since, until). Used by the
	// skilltelemetry_efficacy-report MCP tool (CD-SKILLTELEMETRY-MCP-REPORT).
	EfficacyReport(ctx context.Context, workspaceID string, since, until time.Time) ([]SkillEfficacy, error)
}
