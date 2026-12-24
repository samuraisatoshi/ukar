package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
)

var _ dmapp.JobTimestampStore = (*PgJobTimestampRepo)(nil)

// PgJobTimestampRepo persists last finished_at per (workspace_id, job_type).
// Not workspace-scoped at construction time — workspaceID is passed per call.
type PgJobTimestampRepo struct {
	pool *pgxpool.Pool
}

// NewPgJobTimestampRepo returns a repo backed by pool.
func NewPgJobTimestampRepo(pool *pgxpool.Pool) *PgJobTimestampRepo {
	return &PgJobTimestampRepo{pool: pool}
}

// UpsertFinishedAt inserts or updates finished_at for the given workspace+type.
func (r *PgJobTimestampRepo) UpsertFinishedAt(ctx context.Context, workspaceID, jobType string, finishedAt time.Time) error {
	const q = `
INSERT INTO domainmap_job_timestamps (workspace_id, job_type, finished_at)
VALUES ($1, $2, $3)
ON CONFLICT (workspace_id, job_type) DO UPDATE SET finished_at = EXCLUDED.finished_at`
	if _, err := r.pool.Exec(ctx, q, workspaceID, jobType, finishedAt); err != nil {
		return fmt.Errorf("pg_job_timestamp_repo: upsert ws=%q type=%q: %w", workspaceID, jobType, err)
	}
	return nil
}

// GetFinishedAt returns (t, true, nil) when a row exists, (zero, false, nil)
// when no row exists, or (zero, false, err) on a query error.
func (r *PgJobTimestampRepo) GetFinishedAt(ctx context.Context, workspaceID, jobType string) (time.Time, bool, error) {
	const q = `SELECT finished_at FROM domainmap_job_timestamps WHERE workspace_id = $1 AND job_type = $2`
	var t time.Time
	err := r.pool.QueryRow(ctx, q, workspaceID, jobType).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("pg_job_timestamp_repo: get ws=%q type=%q: %w", workspaceID, jobType, err)
	}
	return t, true, nil
}
