package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/app/oraclemiss"
)

var (
	_ oraclemiss.MissWriter = (*PgOracleMissRepo)(nil)
	_ oraclemiss.MissLister = (*PgOracleMissRepo)(nil)
)

// missListLimit caps how many recent misses ListMisses returns — a simple
// bound against unbounded growth turning gap analysis into a full-table
// scan (very old misses are also the least relevant to "what's missing now").
const missListLimit = 5000

// PgOracleMissRepo persists and lists oracle-search misses (oracle_misses,
// migration 0122). Implements oraclemiss.MissWriter and oraclemiss.MissLister
// structurally.
type PgOracleMissRepo struct {
	pool *pgxpool.Pool
}

// NewPgOracleMissRepo returns a repo backed by pool.
func NewPgOracleMissRepo(pool *pgxpool.Pool) *PgOracleMissRepo {
	return &PgOracleMissRepo{pool: pool}
}

// SaveMiss inserts a new miss row. Called from MissRecorder's detached
// background goroutine — must tolerate being invoked after the originating
// HTTP request has already completed.
func (r *PgOracleMissRepo) SaveMiss(ctx context.Context, m oraclemiss.Miss) error {
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}
	const q = `
INSERT INTO oracle_misses (id, query, best_score, workspace_id, created_at)
VALUES ($1, $2, $3, $4, $5)`
	_, err := r.pool.Exec(ctx, q, uuid.NewString(), m.Query, m.BestScore, m.WorkspaceID, m.CreatedAt)
	if err != nil {
		return fmt.Errorf("pg_oracle_miss_repo: save: %w", err)
	}
	return nil
}

// ListMisses returns the most recent misses, newest first, capped at
// missListLimit.
func (r *PgOracleMissRepo) ListMisses(ctx context.Context) ([]oraclemiss.Miss, error) {
	const q = `
SELECT query, best_score, workspace_id, created_at
FROM oracle_misses
ORDER BY created_at DESC
LIMIT $1`
	rows, err := r.pool.Query(ctx, q, missListLimit)
	if err != nil {
		return nil, fmt.Errorf("pg_oracle_miss_repo: list: %w", err)
	}
	defer rows.Close()

	var out []oraclemiss.Miss
	for rows.Next() {
		var m oraclemiss.Miss
		if err := rows.Scan(&m.Query, &m.BestScore, &m.WorkspaceID, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("pg_oracle_miss_repo: scan: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
