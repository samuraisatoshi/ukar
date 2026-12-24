package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/workspacehealth"
)

var _ workspacehealth.CircuitBreakerRepo = (*PgCircuitBreakerRepo)(nil)

// PgCircuitBreakerRepo persists CircuitBreaker state in workspace_circuit_breakers.
type PgCircuitBreakerRepo struct{ pool *pgxpool.Pool }

// NewPgCircuitBreakerRepo returns a repo backed by pool.
func NewPgCircuitBreakerRepo(pool *pgxpool.Pool) *PgCircuitBreakerRepo {
	return &PgCircuitBreakerRepo{pool: pool}
}

// GetAll returns all persisted circuit breakers.
func (r *PgCircuitBreakerRepo) GetAll(ctx context.Context) ([]*workspacehealth.CircuitBreaker, error) {
	const q = `
SELECT workspace_id, state, failures, threshold, reset_timeout, opened_at
FROM workspace_circuit_breakers`

	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cbs []*workspacehealth.CircuitBreaker
	for rows.Next() {
		cb, err := scanCB(rows)
		if err != nil {
			return nil, err
		}
		cbs = append(cbs, cb)
	}
	return cbs, rows.Err()
}

// Get retrieves the circuit breaker for workspaceID. Returns a default
// (un-persisted) breaker when none exists.
func (r *PgCircuitBreakerRepo) Get(ctx context.Context, workspaceID string) (*workspacehealth.CircuitBreaker, error) {
	const q = `
SELECT workspace_id, state, failures, threshold, reset_timeout, opened_at
FROM workspace_circuit_breakers
WHERE workspace_id = $1`

	row := r.pool.QueryRow(ctx, q, workspaceID)
	cb, err := scanCB(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return workspacehealth.NewCircuitBreaker(workspaceID), nil
	}
	return cb, err
}

// Save upserts the circuit breaker state.
func (r *PgCircuitBreakerRepo) Save(ctx context.Context, cb *workspacehealth.CircuitBreaker) error {
	const q = `
INSERT INTO workspace_circuit_breakers
    (workspace_id, state, failures, threshold, reset_timeout, opened_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, NOW())
ON CONFLICT (workspace_id) DO UPDATE SET
    state         = EXCLUDED.state,
    failures      = EXCLUDED.failures,
    threshold     = EXCLUDED.threshold,
    reset_timeout = EXCLUDED.reset_timeout,
    opened_at     = EXCLUDED.opened_at,
    updated_at    = NOW()`

	var openedAt *time.Time
	if !cb.OpenedAt.IsZero() {
		t := cb.OpenedAt
		openedAt = &t
	}
	_, err := r.pool.Exec(ctx, q,
		cb.WorkspaceID,
		string(cb.State),
		cb.Failures,
		cb.Threshold,
		cb.ResetTimeout.Nanoseconds(),
		openedAt,
	)
	return err
}

func scanCB(row interface{ Scan(dest ...any) error }) (*workspacehealth.CircuitBreaker, error) {
	var (
		wsID         string
		state        string
		failures     int
		threshold    int
		resetNs      int64
		openedAt     *time.Time
	)
	if err := row.Scan(&wsID, &state, &failures, &threshold, &resetNs, &openedAt); err != nil {
		return nil, err
	}
	cb := &workspacehealth.CircuitBreaker{
		WorkspaceID:  wsID,
		State:        workspacehealth.CBState(state),
		Failures:     failures,
		Threshold:    threshold,
		ResetTimeout: time.Duration(resetNs),
	}
	if openedAt != nil {
		cb.OpenedAt = *openedAt
	}
	return cb, nil
}
