package postgres

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/jackc/pgx/v5"
)

// UpsertAssessment inserts or replaces a periodic assessment schedule for a
// (workspace, env) pair (CD-ICG-WORKSPACE-ID-MANDATORY).
func (s *PgICGStore) UpsertAssessment(ctx context.Context, a icg.Assessment) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO icg_assessments (workspace_id, env, interval_minutes, last_run_at, next_run_at, active, auto_discover, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now())
		ON CONFLICT (workspace_id, env) DO UPDATE SET
			interval_minutes = EXCLUDED.interval_minutes,
			last_run_at      = EXCLUDED.last_run_at,
			next_run_at      = EXCLUDED.next_run_at,
			active           = EXCLUDED.active,
			auto_discover    = EXCLUDED.auto_discover,
			updated_at       = now()
	`, a.WorkspaceID, a.Env, a.IntervalMinutes, a.LastRunAt, a.NextRunAt, a.Active, a.AutoDiscover)
	return err
}

// GetAssessment returns the assessment schedule for the given (workspace, env).
func (s *PgICGStore) GetAssessment(ctx context.Context, workspaceID, env string) (icg.Assessment, error) {
	var a icg.Assessment
	err := s.pool.QueryRow(ctx, `
		SELECT workspace_id, env, interval_minutes, last_run_at, next_run_at, active, auto_discover, created_at, updated_at
		FROM icg_assessments WHERE workspace_id = $1 AND env = $2
	`, workspaceID, env).Scan(&a.WorkspaceID, &a.Env, &a.IntervalMinutes, &a.LastRunAt, &a.NextRunAt, &a.Active, &a.AutoDiscover, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return a, icg.ErrAssessmentNotFound
		}
		return a, err
	}
	return a, nil
}

// ListActiveAssessments returns all active assessment schedules due for
// execution, across every workspace — the scheduler ticker iterates every
// (workspace, env) pair, so this intentionally stays unscoped.
func (s *PgICGStore) ListActiveAssessments(ctx context.Context) ([]icg.Assessment, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT workspace_id, env, interval_minutes, last_run_at, next_run_at, active, auto_discover, created_at, updated_at
		FROM icg_assessments WHERE active = TRUE ORDER BY next_run_at
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []icg.Assessment
	for rows.Next() {
		var a icg.Assessment
		if err := rows.Scan(&a.WorkspaceID, &a.Env, &a.IntervalMinutes, &a.LastRunAt, &a.NextRunAt, &a.Active, &a.AutoDiscover, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
