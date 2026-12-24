// Package tokenmetrics holds the PostgreSQL implementation of the token-metrics
// persistence port.
package tokenmetrics

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/tokenmetrics"
)

const createTableSQL = `
CREATE TABLE IF NOT EXISTS token_records (
	id            BIGSERIAL PRIMARY KEY,
	agent_id      TEXT             NOT NULL,
	card_id       TEXT             NOT NULL DEFAULT '',
	sprint_id     TEXT             NOT NULL DEFAULT '',
	model         TEXT             NOT NULL,
	input_tokens  BIGINT           NOT NULL DEFAULT 0,
	output_tokens BIGINT           NOT NULL DEFAULT 0,
	cost_usd      DOUBLE PRECISION NOT NULL DEFAULT 0,
	request_id    TEXT             NOT NULL DEFAULT '',
	recorded_at   TIMESTAMPTZ      NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_token_records_agent   ON token_records (agent_id);
CREATE INDEX IF NOT EXISTS idx_token_records_card    ON token_records (card_id)   WHERE card_id   <> '';
CREATE INDEX IF NOT EXISTS idx_token_records_sprint  ON token_records (sprint_id) WHERE sprint_id <> '';
-- CD-670: idempotency key. ADD COLUMN IF NOT EXISTS upgrades pre-existing tables;
-- the partial unique index is the structural dedup (CD-669 'recorded' set) and only
-- covers non-empty ids, so legacy empty-request_id rows are never deduped.
ALTER TABLE token_records ADD COLUMN IF NOT EXISTS request_id TEXT NOT NULL DEFAULT '';
-- CD-735: persist computed USD cost so aggregate reports sum it accurately across
-- mixed models (recompute-on-read can't sum per-model totals). Legacy rows default 0.
ALTER TABLE token_records ADD COLUMN IF NOT EXISTS cost_usd DOUBLE PRECISION NOT NULL DEFAULT 0;
CREATE UNIQUE INDEX IF NOT EXISTS uq_token_records_request_id ON token_records (request_id) WHERE request_id <> '';
`

// PgRepository is the PostgreSQL implementation of tokenmetrics.TokenMetricsRepository.
type PgRepository struct {
	pool *pgxpool.Pool
}

// NewPgRepository creates and migrates the token_records table, then returns the repo.
// Fails fast if the DB is unreachable or DDL fails.
func NewPgRepository(ctx context.Context, pool *pgxpool.Pool) (*PgRepository, error) {
	if _, err := pool.Exec(ctx, createTableSQL); err != nil {
		return nil, fmt.Errorf("tokenmetrics: migrate: %w", err)
	}
	return &PgRepository{pool: pool}, nil
}

// Save inserts a token record and returns it with its ID. When RequestID is
// non-empty, insertion is idempotent: a re-delivered or shared id conflicts on
// the partial unique index and is a no-op (the CD-669 'Record' guard), and the
// already-persisted row is returned unchanged so per-card aggregates never inflate.
func (r *PgRepository) Save(ctx context.Context, rec tokenmetrics.TokenRecord) (tokenmetrics.TokenRecord, error) {
	const q = `
		INSERT INTO token_records (agent_id, card_id, sprint_id, model, input_tokens, output_tokens, cost_usd, request_id, recorded_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (request_id) WHERE request_id <> '' DO NOTHING
		RETURNING id`
	err := r.pool.QueryRow(ctx, q,
		rec.AgentID,
		rec.CardID,
		rec.SprintID,
		rec.Model,
		rec.InputTokens,
		rec.OutputTokens,
		rec.CostUSD,
		rec.RequestID,
		rec.Timestamp,
	).Scan(&rec.ID)
	if err == nil {
		return rec, nil
	}
	// No row returned ⇒ ON CONFLICT DO NOTHING fired: an event with this
	// request_id is already recorded. Return the existing row (idempotent).
	if errors.Is(err, pgx.ErrNoRows) && rec.RequestID != "" {
		existing, ferr := r.findByRequestID(ctx, rec.RequestID)
		if ferr != nil {
			return tokenmetrics.TokenRecord{}, fmt.Errorf("tokenmetrics: save dedup lookup: %w", ferr)
		}
		return existing, nil
	}
	return tokenmetrics.TokenRecord{}, fmt.Errorf("tokenmetrics: save: %w", err)
}

// findByRequestID loads the single record carrying request_id (the idempotency key).
func (r *PgRepository) findByRequestID(ctx context.Context, requestID string) (tokenmetrics.TokenRecord, error) {
	const q = `SELECT id, agent_id, card_id, sprint_id, model, input_tokens, output_tokens, cost_usd, recorded_at
	           FROM token_records WHERE request_id = $1`
	rec := tokenmetrics.TokenRecord{RequestID: requestID}
	err := r.pool.QueryRow(ctx, q, requestID).Scan(
		&rec.ID, &rec.AgentID, &rec.CardID, &rec.SprintID,
		&rec.Model, &rec.InputTokens, &rec.OutputTokens, &rec.CostUSD, &rec.Timestamp)
	if err != nil {
		return tokenmetrics.TokenRecord{}, fmt.Errorf("tokenmetrics: find by request_id: %w", err)
	}
	return rec, nil
}

// History returns records matching the filter, newest first.
func (r *PgRepository) History(ctx context.Context, f tokenmetrics.RecordFilter) ([]tokenmetrics.TokenRecord, error) {
	q := `SELECT id, agent_id, card_id, sprint_id, model, input_tokens, output_tokens, cost_usd, recorded_at
	      FROM token_records
	      WHERE ($1 = '' OR agent_id = $1)
	        AND ($2 = '' OR card_id  = $2)
	        AND ($3 = '' OR sprint_id = $3)
	      ORDER BY recorded_at DESC
	      LIMIT $4`
	rows, err := r.pool.Query(ctx, q, f.AgentID, f.CardID, f.SprintID, f.Limit)
	if err != nil {
		return nil, fmt.Errorf("tokenmetrics: history: %w", err)
	}
	defer rows.Close()
	var out []tokenmetrics.TokenRecord
	for rows.Next() {
		var rec tokenmetrics.TokenRecord
		if err := rows.Scan(&rec.ID, &rec.AgentID, &rec.CardID, &rec.SprintID,
			&rec.Model, &rec.InputTokens, &rec.OutputTokens, &rec.CostUSD, &rec.Timestamp); err != nil {
			return nil, fmt.Errorf("tokenmetrics: history scan: %w", err)
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// AgentReport returns per-agent aggregates, optionally filtered by sprint.
func (r *PgRepository) AgentReport(ctx context.Context, sprintID string) ([]tokenmetrics.AgentReport, error) {
	q := `SELECT agent_id,
	             SUM(input_tokens)          AS total_input,
	             SUM(output_tokens)         AS total_output,
	             COUNT(*)                   AS record_count,
	             COALESCE(SUM(cost_usd), 0) AS total_cost
	      FROM token_records
	      WHERE ($1 = '' OR sprint_id = $1)
	      GROUP BY agent_id
	      ORDER BY (SUM(input_tokens)+SUM(output_tokens)) DESC`
	rows, err := r.pool.Query(ctx, q, sprintID)
	if err != nil {
		return nil, fmt.Errorf("tokenmetrics: agent-report: %w", err)
	}
	defer rows.Close()
	var out []tokenmetrics.AgentReport
	for rows.Next() {
		var row tokenmetrics.AgentReport
		if err := rows.Scan(&row.AgentID, &row.TotalInput, &row.TotalOutput, &row.RecordCount, &row.CostUSD); err != nil {
			return nil, fmt.Errorf("tokenmetrics: agent-report scan: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// CardReport returns per-card aggregates, optionally filtered to a single card.
func (r *PgRepository) CardReport(ctx context.Context, cardID string) ([]tokenmetrics.CardReport, error) {
	q := `SELECT card_id,
	             SUM(input_tokens)          AS total_input,
	             SUM(output_tokens)         AS total_output,
	             COUNT(*)                   AS record_count,
	             COALESCE(SUM(cost_usd), 0) AS total_cost
	      FROM token_records
	      WHERE card_id <> ''
	        AND ($1 = '' OR card_id = $1)
	      GROUP BY card_id
	      ORDER BY (SUM(input_tokens)+SUM(output_tokens)) DESC`
	rows, err := r.pool.Query(ctx, q, cardID)
	if err != nil {
		return nil, fmt.Errorf("tokenmetrics: card-report: %w", err)
	}
	defer rows.Close()
	var out []tokenmetrics.CardReport
	for rows.Next() {
		var row tokenmetrics.CardReport
		if err := rows.Scan(&row.CardID, &row.TotalInput, &row.TotalOutput, &row.RecordCount, &row.CostUSD); err != nil {
			return nil, fmt.Errorf("tokenmetrics: card-report scan: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// CardReportByIDs returns per-card aggregates restricted to the given card IDs.
func (r *PgRepository) CardReportByIDs(ctx context.Context, cardIDs []string) ([]tokenmetrics.CardReport, error) {
	if len(cardIDs) == 0 {
		return []tokenmetrics.CardReport{}, nil
	}
	q := `SELECT card_id,
	             SUM(input_tokens)          AS total_input,
	             SUM(output_tokens)         AS total_output,
	             COUNT(*)                   AS record_count,
	             COALESCE(SUM(cost_usd), 0) AS total_cost
	      FROM token_records
	      WHERE card_id = ANY($1)
	      GROUP BY card_id
	      ORDER BY (SUM(input_tokens)+SUM(output_tokens)) DESC`
	rows, err := r.pool.Query(ctx, q, cardIDs)
	if err != nil {
		return nil, fmt.Errorf("tokenmetrics: card-report-by-ids: %w", err)
	}
	defer rows.Close()
	out := []tokenmetrics.CardReport{}
	for rows.Next() {
		var row tokenmetrics.CardReport
		if err := rows.Scan(&row.CardID, &row.TotalInput, &row.TotalOutput, &row.RecordCount, &row.CostUSD); err != nil {
			return nil, fmt.Errorf("tokenmetrics: card-report-by-ids scan: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// SprintReport returns per-sprint aggregates, optionally filtered to a single sprint.
func (r *PgRepository) SprintReport(ctx context.Context, sprintID string) ([]tokenmetrics.SprintReport, error) {
	q := `SELECT sprint_id,
	             SUM(input_tokens)          AS total_input,
	             SUM(output_tokens)         AS total_output,
	             COUNT(*)                   AS record_count,
	             COALESCE(SUM(cost_usd), 0) AS total_cost
	      FROM token_records
	      WHERE sprint_id <> ''
	        AND ($1 = '' OR sprint_id = $1)
	      GROUP BY sprint_id
	      ORDER BY (SUM(input_tokens)+SUM(output_tokens)) DESC`
	rows, err := r.pool.Query(ctx, q, sprintID)
	if err != nil {
		return nil, fmt.Errorf("tokenmetrics: sprint-report: %w", err)
	}
	defer rows.Close()
	var out []tokenmetrics.SprintReport
	for rows.Next() {
		var row tokenmetrics.SprintReport
		if err := rows.Scan(&row.SprintID, &row.TotalInput, &row.TotalOutput, &row.RecordCount, &row.CostUSD); err != nil {
			return nil, fmt.Errorf("tokenmetrics: sprint-report scan: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// Summary returns workspace-wide token metrics.
func (r *PgRepository) Summary(ctx context.Context) (tokenmetrics.Summary, error) {
	const q = `
		SELECT
			COALESCE(SUM(input_tokens),  0),
			COALESCE(SUM(output_tokens), 0),
			COUNT(*),
			COUNT(DISTINCT agent_id),
			COUNT(DISTINCT NULLIF(card_id,   '')),
			COUNT(DISTINCT NULLIF(sprint_id, '')),
			COALESCE(SUM(cost_usd), 0)
		FROM token_records`
	var s tokenmetrics.Summary
	err := r.pool.QueryRow(ctx, q).Scan(
		&s.TotalInput, &s.TotalOutput, &s.RecordCount,
		&s.AgentCount, &s.CardCount, &s.SprintCount, &s.CostUSD,
	)
	if err != nil {
		return tokenmetrics.Summary{}, fmt.Errorf("tokenmetrics: summary: %w", err)
	}
	return s, nil
}
