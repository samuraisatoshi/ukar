package tokenmetrics

import "context"

// RecordFilter constrains history and report queries.
type RecordFilter struct {
	AgentID  string
	CardID   string
	SprintID string
	Limit    int
}

// TokenMetricsRepository is the persistence port for token records.
// Implementations must live in infra — never import infra from this package.
type TokenMetricsRepository interface {
	// Save persists a new token record and returns it with ID assigned.
	Save(ctx context.Context, r TokenRecord) (TokenRecord, error)

	// History returns records matching filter, ordered by timestamp desc.
	History(ctx context.Context, f RecordFilter) ([]TokenRecord, error)

	// AgentReport returns per-agent aggregates, optionally scoped to a sprint.
	AgentReport(ctx context.Context, sprintID string) ([]AgentReport, error)

	// CardReport returns per-card aggregates, optionally scoped to a card.
	CardReport(ctx context.Context, cardID string) ([]CardReport, error)

	// CardReportByIDs returns per-card aggregates restricted to the given card IDs
	// (used to roll usage up to an epic / roadmap whose card set is known).
	CardReportByIDs(ctx context.Context, cardIDs []string) ([]CardReport, error)

	// SprintReport returns per-sprint aggregates, optionally scoped to a sprint.
	SprintReport(ctx context.Context, sprintID string) ([]SprintReport, error)

	// Summary returns workspace-wide metrics.
	Summary(ctx context.Context) (Summary, error)
}
