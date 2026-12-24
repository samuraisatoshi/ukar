package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/app/toolerror"
)

var (
	_ toolerror.Writer = (*PgToolErrorRepo)(nil)
	_ toolerror.Lister = (*PgToolErrorRepo)(nil)
)

// toolErrorListLimit caps how many recent errors ListErrors returns — same
// bound rationale as oracle_misses' missListLimit.
const toolErrorListLimit = 5000

// PgToolErrorRepo persists and lists tool-execution errors
// (tool_execution_errors, migration 0131). Implements toolerror.Writer and
// toolerror.Lister structurally.
type PgToolErrorRepo struct {
	pool *pgxpool.Pool
}

// NewPgToolErrorRepo returns a repo backed by pool.
func NewPgToolErrorRepo(pool *pgxpool.Pool) *PgToolErrorRepo {
	return &PgToolErrorRepo{pool: pool}
}

// SaveError inserts a new error row. Called from Recorder's detached
// background goroutine — must tolerate being invoked after the originating
// HTTP request has already completed.
func (r *PgToolErrorRepo) SaveError(ctx context.Context, e toolerror.ToolError) error {
	if e.OccurredAt.IsZero() {
		e.OccurredAt = time.Now().UTC()
	}
	const q = `
INSERT INTO tool_execution_errors (id, tool_name, workspace_id, status_code, error_message, occurred_at)
VALUES ($1, $2, $3, $4, $5, $6)`
	_, err := r.pool.Exec(ctx, q, uuid.NewString(), e.ToolName, e.WorkspaceID, e.StatusCode, e.ErrorMessage, e.OccurredAt)
	if err != nil {
		return fmt.Errorf("pg_tool_error_repo: save: %w", err)
	}
	return nil
}

// ListErrors returns the most recent errors, newest first, capped at
// toolErrorListLimit.
func (r *PgToolErrorRepo) ListErrors(ctx context.Context) ([]toolerror.ToolError, error) {
	const q = `
SELECT tool_name, workspace_id, status_code, error_message, occurred_at
FROM tool_execution_errors
ORDER BY occurred_at DESC
LIMIT $1`
	rows, err := r.pool.Query(ctx, q, toolErrorListLimit)
	if err != nil {
		return nil, fmt.Errorf("pg_tool_error_repo: list: %w", err)
	}
	defer rows.Close()

	var out []toolerror.ToolError
	for rows.Next() {
		var e toolerror.ToolError
		if err := rows.Scan(&e.ToolName, &e.WorkspaceID, &e.StatusCode, &e.ErrorMessage, &e.OccurredAt); err != nil {
			return nil, fmt.Errorf("pg_tool_error_repo: scan: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
