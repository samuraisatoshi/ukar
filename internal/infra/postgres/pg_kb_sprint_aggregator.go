package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/kb"
)

var _ kb.KBSprintAggregator = (*PgKBSprintAggregator)(nil)

// PgKBSprintAggregator summarises KB entries captured during a sprint.
type PgKBSprintAggregator struct {
	pool *pgxpool.Pool
}

// NewPgKBSprintAggregator returns an aggregator backed by pool.
func NewPgKBSprintAggregator(pool *pgxpool.Pool) *PgKBSprintAggregator {
	return &PgKBSprintAggregator{pool: pool}
}

// Summarize queries workspace_kb entries whose card_id belongs to sprintID,
// then builds the full SprintKBSummary. Returns nil, nil when no entries exist.
func (a *PgKBSprintAggregator) Summarize(ctx context.Context, sprintID, workspaceID string) (*kb.SprintKBSummary, error) {
	const q = `
SELECT kb.id, kb.problem, kb.confidence, kb.status, kb.success_count,
       COALESCE(kb.failed_attempts, '[]'::jsonb) AS failed_attempts
FROM workspace_kb kb
JOIN kb_cards c ON c.id = kb.card_id AND c.sprint_id = $1
WHERE kb.workspace_id = $2
ORDER BY kb.confidence DESC`

	rows, err := a.pool.Query(ctx, q, sprintID, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_kb_sprint_aggregator: query: %w", err)
	}
	defer rows.Close()

	type row struct {
		id             string
		problem        string
		confidence     float32
		status         string
		successCount   int
		failedAttempts []byte
	}
	var allRows []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.problem, &r.confidence, &r.status, &r.successCount, &r.failedAttempts); err != nil {
			return nil, fmt.Errorf("pg_kb_sprint_aggregator: scan: %w", err)
		}
		allRows = append(allRows, r)
	}
	if rows.Err() != nil {
		return nil, fmt.Errorf("pg_kb_sprint_aggregator: rows: %w", rows.Err())
	}
	if len(allRows) == 0 {
		return nil, nil
	}

	summary := &kb.SprintKBSummary{Count: len(allRows)}
	taughtUsCount := make(map[string]int)

	for _, r := range allRows {
		ref := kb.KBRef{
			ID:         r.id,
			Title:      excerpt931(r.problem, 80),
			Confidence: r.confidence,
			Status:     r.status,
		}
		summary.Entries = append(summary.Entries, ref)

		switch {
		case r.confidence >= 0.85:
			summary.ConfidenceTiers.High++
		case r.confidence >= 0.65:
			summary.ConfidenceTiers.Medium++
		default:
			summary.ConfidenceTiers.Low++
		}

		if r.status == "published" && r.confidence >= 0.85 && r.successCount >= 3 {
			summary.EscalationCandidates = append(summary.EscalationCandidates, ref)
		}

		// Extract taught_us from failed_attempts JSONB.
		var attempts []struct {
			TaughtUs string `json:"taught_us"`
		}
		if err := json.Unmarshal(r.failedAttempts, &attempts); err == nil {
			for _, fa := range attempts {
				if fa.TaughtUs != "" {
					taughtUsCount[fa.TaughtUs]++
				}
			}
		}
	}

	// Top-3 taught_us insights by frequency.
	type insight struct {
		text  string
		count int
	}
	insights := make([]insight, 0, len(taughtUsCount))
	for t, c := range taughtUsCount {
		insights = append(insights, insight{t, c})
	}
	sort.Slice(insights, func(i, j int) bool { return insights[i].count > insights[j].count })
	for i := 0; i < len(insights) && i < 3; i++ {
		summary.FailedAttemptInsights = append(summary.FailedAttemptInsights,
			fmt.Sprintf("%dx: %s", insights[i].count, excerpt931(insights[i].text, 120)))
	}

	return summary, nil
}

func excerpt931(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "..."
}
