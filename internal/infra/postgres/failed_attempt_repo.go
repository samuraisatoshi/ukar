package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
)

var _ ctxdomain.FailedAttemptRepository = (*PgFailedAttemptRepo)(nil)

// PgFailedAttemptRepo implements ctxdomain.FailedAttemptRepository over PostgreSQL.
type PgFailedAttemptRepo struct {
	pool *pgxpool.Pool
}

// NewPgFailedAttemptRepo constructs a PgFailedAttemptRepo backed by pool.
func NewPgFailedAttemptRepo(pool *pgxpool.Pool) *PgFailedAttemptRepo {
	return &PgFailedAttemptRepo{pool: pool}
}

// Save inserts a FailedAttempt row scoped to a.WorkspaceID.
func (r *PgFailedAttemptRepo) Save(ctx context.Context, a ctxdomain.FailedAttempt) error {
	const q = `
INSERT INTO context_failed_attempts (
    id, workspace_id, session_id, card_id, task_id,
    approach, error_summary, error_fingerprint, premise_id, created_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`
	_, err := r.pool.Exec(ctx, q,
		a.ID, a.WorkspaceID, a.SessionID, a.CardID, a.TaskID,
		a.Approach, a.ErrorSummary, a.ErrorFingerprint, a.PremiseID, a.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("pg_failed_attempt_repo: save id=%q: %w", a.ID, err)
	}
	return nil
}

// CountByFingerprint counts matching failed attempts scoped by card_id, or session_id when card_id is empty.
func (r *PgFailedAttemptRepo) CountByFingerprint(ctx context.Context, workspaceID, cardID, sessionID, fingerprint string) (int, error) {
	var (
		q    string
		args []any
	)
	switch {
	case cardID != "":
		q = `SELECT COUNT(*) FROM context_failed_attempts
		     WHERE workspace_id = $1 AND card_id = $2 AND error_fingerprint = $3`
		args = []any{workspaceID, cardID, fingerprint}
	case sessionID != "":
		q = `SELECT COUNT(*) FROM context_failed_attempts
		     WHERE workspace_id = $1 AND card_id = '' AND session_id = $2 AND error_fingerprint = $3`
		args = []any{workspaceID, sessionID, fingerprint}
	default:
		q = `SELECT COUNT(*) FROM context_failed_attempts
		     WHERE workspace_id = $1 AND card_id = '' AND session_id = '' AND error_fingerprint = $2`
		args = []any{workspaceID, fingerprint}
	}
	var count int
	if err := r.pool.QueryRow(ctx, q, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("pg_failed_attempt_repo: count ws=%q card=%q session=%q: %w", workspaceID, cardID, sessionID, err)
	}
	return count, nil
}

// ListRecent returns recent failed attempts matching filter ordered newest first.
func (r *PgFailedAttemptRepo) ListRecent(ctx context.Context, workspaceID string, filter ctxdomain.FailedAttemptFilter) ([]ctxdomain.FailedAttempt, error) {
	q := `SELECT id, workspace_id, session_id, card_id, task_id,
	             approach, error_summary, error_fingerprint, premise_id, created_at
	      FROM context_failed_attempts
	      WHERE workspace_id = $1`
	args := []any{workspaceID}

	if filter.CardID != "" {
		args = append(args, filter.CardID)
		q += fmt.Sprintf(" AND card_id = $%d", len(args))
	} else if filter.SessionID != "" {
		args = append(args, filter.SessionID)
		q += fmt.Sprintf(" AND session_id = $%d", len(args))
	}
	if filter.TaskID != "" {
		args = append(args, filter.TaskID)
		q += fmt.Sprintf(" AND task_id = $%d", len(args))
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 20
	} else if limit > 50 {
		limit = 50
	}
	args = append(args, limit)
	q += fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d", len(args))

	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("pg_failed_attempt_repo: list ws=%q: %w", workspaceID, err)
	}
	defer rows.Close()

	var out []ctxdomain.FailedAttempt
	for rows.Next() {
		var a ctxdomain.FailedAttempt
		if err := rows.Scan(
			&a.ID, &a.WorkspaceID, &a.SessionID, &a.CardID, &a.TaskID,
			&a.Approach, &a.ErrorSummary, &a.ErrorFingerprint, &a.PremiseID, &a.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("pg_failed_attempt_repo: scan: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
