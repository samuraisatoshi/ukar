package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/workspacehealth"
)

var _ workspacehealth.DegradationWriter = (*PgDegradationRepo)(nil)
var _ workspacehealth.DegradationReader = (*PgDegradationRepo)(nil)

// PgDegradationRepo implements DegradationWriter and DegradationReader.
// The underlying table is append-only (REVOKE UPDATE/DELETE/TRUNCATE FROM PUBLIC).
type PgDegradationRepo struct{ pool *pgxpool.Pool }

// NewPgDegradationRepo returns a repo backed by pool.
func NewPgDegradationRepo(pool *pgxpool.Pool) *PgDegradationRepo {
	return &PgDegradationRepo{pool: pool}
}

// Append inserts a new DegradationEvent. Callers must set event.ID before calling.
func (r *PgDegradationRepo) Append(ctx context.Context, event workspacehealth.DegradationEvent) error {
	const q = `
INSERT INTO workspace_degradation_log (id, workspace_id, from_status, to_status, occurred_at)
VALUES ($1, $2, $3, $4, $5)`

	_, err := r.pool.Exec(ctx, q,
		event.ID,
		event.WorkspaceID,
		string(event.FromStatus),
		string(event.ToStatus),
		event.OccurredAt,
	)
	return err
}

// ListRecent returns up to limit events for workspaceID ordered by occurred_at DESC.
// limit ≤ 0 defaults to 100.
func (r *PgDegradationRepo) ListRecent(ctx context.Context, workspaceID string, limit int) ([]workspacehealth.DegradationEvent, error) {
	if limit <= 0 {
		limit = 100
	}
	const q = `
SELECT id, workspace_id, from_status, to_status, occurred_at
FROM workspace_degradation_log
WHERE workspace_id = $1
ORDER BY occurred_at DESC
LIMIT $2`

	rows, err := r.pool.Query(ctx, q, workspaceID, limit)
	if err != nil {
		return nil, fmt.Errorf("degradation list: %w", err)
	}
	defer rows.Close()

	var events []workspacehealth.DegradationEvent
	for rows.Next() {
		var (
			id          string
			wsID        string
			fromStatus  string
			toStatus    string
			occurredAt  time.Time
		)
		if err := rows.Scan(&id, &wsID, &fromStatus, &toStatus, &occurredAt); err != nil {
			return nil, fmt.Errorf("degradation scan: %w", err)
		}
		events = append(events, workspacehealth.DegradationEvent{
			ID:          id,
			WorkspaceID: wsID,
			FromStatus:  workspacehealth.HealthStatus(fromStatus),
			ToStatus:    workspacehealth.HealthStatus(toStatus),
			OccurredAt:  occurredAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return events, nil
}
