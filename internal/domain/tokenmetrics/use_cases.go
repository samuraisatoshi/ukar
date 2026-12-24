package tokenmetrics

import (
	"context"
	"fmt"
	"time"
)

// RecordCmd is the input for recording a token usage event.
type RecordCmd struct {
	RequestID    string // idempotency key; empty = legacy always-insert (CD-670)
	WorkspaceID  string // effective workspace (X-Ukar-Workspace or boot default); stamped but not yet persisted to DB (CD-711)
	AgentID      string
	CardID       string
	SprintID     string
	Model        string
	Operation    Operation
	InputTokens  int64
	OutputTokens int64
}

// HistoryCmd filters the usage history query.
type HistoryCmd struct {
	AgentID  string
	CardID   string
	SprintID string
	Limit    int
}

// AgentReportCmd scopes the agent report query.
type AgentReportCmd struct {
	AgentID  string
	SprintID string
}

// CardReportCmd scopes the card report query.
type CardReportCmd struct {
	CardID string
}

// SprintReportCmd scopes the sprint report query.
type SprintReportCmd struct {
	SprintID  string
	BudgetUSD float64 // optional: when > 0, computes AlertLevel
}

// EpicReportCmd scopes the epic report query. CardIDs are the epic's cards,
// resolved by the caller — token records do not carry epic_id (CD-735).
type EpicReportCmd struct {
	EpicID  string
	CardIDs []string
}

// UseCases is the token-metrics application facade.
type UseCases struct {
	repo  TokenMetricsRepository
	clock func() time.Time
}

// NewUseCases constructs the use-cases with a real clock by default.
func NewUseCases(repo TokenMetricsRepository) *UseCases {
	return &UseCases{repo: repo, clock: time.Now}
}

// Record persists a token usage event.
func (uc *UseCases) Record(ctx context.Context, cmd RecordCmd) (TokenRecord, error) {
	if cmd.AgentID == "" {
		return TokenRecord{}, fmt.Errorf("tokenmetrics: agent_id is required")
	}
	if cmd.Model == "" {
		return TokenRecord{}, fmt.Errorf("tokenmetrics: model is required")
	}
	if cmd.InputTokens < 0 || cmd.OutputTokens < 0 {
		return TokenRecord{}, fmt.Errorf("tokenmetrics: token counts must be non-negative")
	}
	op := cmd.Operation
	if op == "" {
		op = OpUnknown
	}
	r := TokenRecord{
		RequestID:    cmd.RequestID,
		AgentID:      cmd.AgentID,
		CardID:       cmd.CardID,
		SprintID:     cmd.SprintID,
		Model:        cmd.Model,
		Operation:    op,
		InputTokens:  cmd.InputTokens,
		OutputTokens: cmd.OutputTokens,
		CostUSD:      ComputeCostUSD(cmd.Model, cmd.InputTokens, cmd.OutputTokens),
		Timestamp:    uc.clock(),
	}
	return uc.repo.Save(ctx, r)
}

// History returns usage records with optional filters.
func (uc *UseCases) History(ctx context.Context, cmd HistoryCmd) ([]TokenRecord, error) {
	limit := cmd.Limit
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	return uc.repo.History(ctx, RecordFilter{
		AgentID:  cmd.AgentID,
		CardID:   cmd.CardID,
		SprintID: cmd.SprintID,
		Limit:    limit,
	})
}

// AgentReport returns per-agent token aggregates.
func (uc *UseCases) AgentReport(ctx context.Context, cmd AgentReportCmd) ([]AgentReport, error) {
	rows, err := uc.repo.AgentReport(ctx, cmd.SprintID)
	if err != nil {
		return nil, err
	}
	if cmd.AgentID == "" {
		return rows, nil
	}
	// Filter to requested agent.
	filtered := rows[:0]
	for _, r := range rows {
		if r.AgentID == cmd.AgentID {
			filtered = append(filtered, r)
		}
	}
	return filtered, nil
}

// CardReport returns per-card token aggregates.
func (uc *UseCases) CardReport(ctx context.Context, cmd CardReportCmd) ([]CardReport, error) {
	return uc.repo.CardReport(ctx, cmd.CardID)
}

// EpicReport aggregates token usage across the cards of an epic. Per-card rows
// come from the repository; epic totals are summed here. Missing costs (legacy
// records) are recomputed with the default model price, mirroring SprintReport.
func (uc *UseCases) EpicReport(ctx context.Context, cmd EpicReportCmd) (EpicReport, error) {
	out := EpicReport{EpicID: cmd.EpicID, Cards: []CardReport{}}
	if len(cmd.CardIDs) == 0 {
		return out, nil
	}
	rows, err := uc.repo.CardReportByIDs(ctx, cmd.CardIDs)
	if err != nil {
		return EpicReport{}, err
	}
	for i := range rows {
		if rows[i].CostUSD == 0 && rows[i].TotalTokens() > 0 {
			rows[i].CostUSD = ComputeCostUSD("", rows[i].TotalInput, rows[i].TotalOutput)
		}
		out.TotalInput += rows[i].TotalInput
		out.TotalOutput += rows[i].TotalOutput
		out.RecordCount += rows[i].RecordCount
		out.CostUSD += rows[i].CostUSD
	}
	out.CardCount = int64(len(rows))
	out.Cards = rows
	return out, nil
}

// SprintReport returns per-sprint token aggregates with optional budget alerting.
func (uc *UseCases) SprintReport(ctx context.Context, cmd SprintReportCmd) ([]SprintReport, error) {
	rows, err := uc.repo.SprintReport(ctx, cmd.SprintID)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i].CostUSD == 0 && rows[i].TotalTokens() > 0 {
			rows[i].CostUSD = ComputeCostUSD("", rows[i].TotalInput, rows[i].TotalOutput)
		}
	}
	if cmd.BudgetUSD <= 0 {
		return rows, nil
	}
	for i := range rows {
		rows[i].BudgetUSD = cmd.BudgetUSD
		pct := rows[i].CostUSD / cmd.BudgetUSD
		switch {
		case pct >= 1.0:
			rows[i].AlertLevel = "exceeded"
		case pct >= 0.8:
			rows[i].AlertLevel = "warn"
		default:
			rows[i].AlertLevel = "ok"
		}
	}
	return rows, nil
}

// Summary returns workspace-wide token metrics.
func (uc *UseCases) Summary(ctx context.Context) (Summary, error) {
	return uc.repo.Summary(ctx)
}
