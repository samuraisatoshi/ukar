package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/app/guidefactory"
)

var _ guidefactory.ReviewStore = (*PgOracleGuideDraftRepo)(nil)

// PgOracleGuideDraftRepo persists guidefactory.ReviewItems (oracle_guide_drafts,
// migration 0123) — the guide-draft factory's pending_review -> approved |
// rejected review queue (EP-106 Wave 3, GF-T04). Mirrors the style of
// PgOracleMissRepo (CD-ORACLE-MISS-TELEMETRY): one table, thin hand-written
// SQL, no ORM.
type PgOracleGuideDraftRepo struct {
	pool *pgxpool.Pool
}

// NewPgOracleGuideDraftRepo returns a repo backed by pool.
func NewPgOracleGuideDraftRepo(pool *pgxpool.Pool) *PgOracleGuideDraftRepo {
	return &PgOracleGuideDraftRepo{pool: pool}
}

// Save inserts a new ReviewItem row.
func (r *PgOracleGuideDraftRepo) Save(ctx context.Context, item guidefactory.ReviewItem) error {
	issues, err := json.Marshal(item.Lint.Issues)
	if err != nil {
		return fmt.Errorf("pg_oracle_guide_draft_repo: marshal issues for %q: %w", item.ID, err)
	}
	const q = `
INSERT INTO oracle_guide_drafts (id, tool_name, markdown, go_file, ts_file, model, lint_passed, lint_issues, status, reject_reason)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`
	if _, err := r.pool.Exec(ctx, q,
		item.ID, item.Draft.ToolName, item.Draft.Markdown, item.Draft.GoFile, item.Draft.TSFile, item.Draft.Model,
		item.Lint.Passed, issues, item.Status, item.RejectReason,
	); err != nil {
		return fmt.Errorf("pg_oracle_guide_draft_repo: save %q: %w", item.ID, err)
	}
	return nil
}

// Get returns the ReviewItem for id, or an error if no row matches.
func (r *PgOracleGuideDraftRepo) Get(ctx context.Context, id string) (guidefactory.ReviewItem, error) {
	const q = `
SELECT id, tool_name, markdown, go_file, ts_file, model, lint_passed, lint_issues, status, reject_reason
FROM oracle_guide_drafts WHERE id = $1`
	item, err := scanGuideDraftRow(r.pool.QueryRow(ctx, q, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return guidefactory.ReviewItem{}, fmt.Errorf("pg_oracle_guide_draft_repo: get %q: not found", id)
		}
		return guidefactory.ReviewItem{}, fmt.Errorf("pg_oracle_guide_draft_repo: get %q: %w", id, err)
	}
	return item, nil
}

// UpdateStatus transitions id to status, recording rejectReason (empty on approve).
func (r *PgOracleGuideDraftRepo) UpdateStatus(ctx context.Context, id string, status guidefactory.ReviewStatus, rejectReason string) error {
	const q = `UPDATE oracle_guide_drafts SET status = $2, reject_reason = $3 WHERE id = $1`
	tag, err := r.pool.Exec(ctx, q, id, string(status), rejectReason)
	if err != nil {
		return fmt.Errorf("pg_oracle_guide_draft_repo: update status %q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("pg_oracle_guide_draft_repo: update status %q: not found", id)
	}
	return nil
}

// ListByStatus returns every ReviewItem currently in status, oldest first.
func (r *PgOracleGuideDraftRepo) ListByStatus(ctx context.Context, status guidefactory.ReviewStatus) ([]guidefactory.ReviewItem, error) {
	const q = `
SELECT id, tool_name, markdown, go_file, ts_file, model, lint_passed, lint_issues, status, reject_reason
FROM oracle_guide_drafts WHERE status = $1 ORDER BY created_at ASC`
	rows, err := r.pool.Query(ctx, q, string(status))
	if err != nil {
		return nil, fmt.Errorf("pg_oracle_guide_draft_repo: list by status %q: %w", status, err)
	}
	defer rows.Close()

	var out []guidefactory.ReviewItem
	for rows.Next() {
		item, err := scanGuideDraftRow(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_oracle_guide_draft_repo: scan: %w", err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// guideDraftRowScanner abstracts pgx.Row and pgx.Rows, both of which expose
// Scan with the identical signature, so Get and ListByStatus share one
// column-mapping function.
type guideDraftRowScanner interface {
	Scan(dest ...any) error
}

func scanGuideDraftRow(row guideDraftRowScanner) (guidefactory.ReviewItem, error) {
	var item guidefactory.ReviewItem
	var status string
	var issuesRaw []byte
	if err := row.Scan(
		&item.ID, &item.Draft.ToolName, &item.Draft.Markdown, &item.Draft.GoFile, &item.Draft.TSFile, &item.Draft.Model,
		&item.Lint.Passed, &issuesRaw, &status, &item.RejectReason,
	); err != nil {
		return guidefactory.ReviewItem{}, err
	}
	item.Status = guidefactory.ReviewStatus(status)
	if len(issuesRaw) > 0 {
		if err := json.Unmarshal(issuesRaw, &item.Lint.Issues); err != nil {
			return guidefactory.ReviewItem{}, fmt.Errorf("unmarshal lint_issues: %w", err)
		}
	}
	return item, nil
}

