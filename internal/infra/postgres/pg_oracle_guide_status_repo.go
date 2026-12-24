package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/app/oraclestale"
)

var _ oraclestale.GuideStatusStore = (*PgOracleGuideStatusRepo)(nil)

// PgOracleGuideStatusRepo persists oraclestale.GuideStatus rows
// (oracle_guide_status, migration 0124) — the staleness watch's ok /
// needs_review state per tool_name (EP-106 Wave 4, CD-ORACLE-STALENESS-WATCH-T03).
// Mirrors PgOracleGuideDraftRepo's style: one table, thin hand-written SQL,
// no ORM.
type PgOracleGuideStatusRepo struct {
	pool *pgxpool.Pool
}

// NewPgOracleGuideStatusRepo returns a repo backed by pool.
func NewPgOracleGuideStatusRepo(pool *pgxpool.Pool) *PgOracleGuideStatusRepo {
	return &PgOracleGuideStatusRepo{pool: pool}
}

// Upsert inserts or replaces the GuideStatus row for s.ToolName.
func (r *PgOracleGuideStatusRepo) Upsert(ctx context.Context, s oraclestale.GuideStatus) error {
	files, err := json.Marshal(s.LastCommitFiles)
	if err != nil {
		return fmt.Errorf("pg_oracle_guide_status_repo: marshal last_commit_files for %q: %w", s.ToolName, err)
	}
	const q = `
INSERT INTO oracle_guide_status (tool_name, status, last_commit_sha, last_commit_files, marked_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tool_name) DO UPDATE SET
    status = EXCLUDED.status,
    last_commit_sha = EXCLUDED.last_commit_sha,
    last_commit_files = EXCLUDED.last_commit_files,
    marked_at = EXCLUDED.marked_at`
	if _, err := r.pool.Exec(ctx, q, s.ToolName, string(s.Status), s.LastCommitSHA, files, s.MarkedAt); err != nil {
		return fmt.Errorf("pg_oracle_guide_status_repo: upsert %q: %w", s.ToolName, err)
	}
	return nil
}

// Get returns the GuideStatus for toolName, or an error if no row matches.
func (r *PgOracleGuideStatusRepo) Get(ctx context.Context, toolName string) (oraclestale.GuideStatus, error) {
	const q = `
SELECT tool_name, status, last_commit_sha, last_commit_files, marked_at
FROM oracle_guide_status WHERE tool_name = $1`
	s, err := scanGuideStatusRow(r.pool.QueryRow(ctx, q, toolName))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return oraclestale.GuideStatus{}, fmt.Errorf("pg_oracle_guide_status_repo: get %q: not found", toolName)
		}
		return oraclestale.GuideStatus{}, fmt.Errorf("pg_oracle_guide_status_repo: get %q: %w", toolName, err)
	}
	return s, nil
}

// ListByStatus returns every GuideStatus row currently in status.
func (r *PgOracleGuideStatusRepo) ListByStatus(ctx context.Context, status string) ([]oraclestale.GuideStatus, error) {
	const q = `
SELECT tool_name, status, last_commit_sha, last_commit_files, marked_at
FROM oracle_guide_status WHERE status = $1 ORDER BY tool_name ASC`
	rows, err := r.pool.Query(ctx, q, status)
	if err != nil {
		return nil, fmt.Errorf("pg_oracle_guide_status_repo: list by status %q: %w", status, err)
	}
	defer rows.Close()

	var out []oraclestale.GuideStatus
	for rows.Next() {
		s, err := scanGuideStatusRow(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_oracle_guide_status_repo: scan: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// guideStatusRowScanner abstracts pgx.Row and pgx.Rows, both of which expose
// Scan with the identical signature, so Get and ListByStatus share one
// column-mapping function.
type guideStatusRowScanner interface {
	Scan(dest ...any) error
}

func scanGuideStatusRow(row guideStatusRowScanner) (oraclestale.GuideStatus, error) {
	var s oraclestale.GuideStatus
	var status string
	var filesRaw []byte
	if err := row.Scan(&s.ToolName, &status, &s.LastCommitSHA, &filesRaw, &s.MarkedAt); err != nil {
		return oraclestale.GuideStatus{}, err
	}
	s.Status = oraclestale.ReviewStatus(status)
	if len(filesRaw) > 0 {
		if err := json.Unmarshal(filesRaw, &s.LastCommitFiles); err != nil {
			return oraclestale.GuideStatus{}, fmt.Errorf("unmarshal last_commit_files: %w", err)
		}
	}
	return s, nil
}
