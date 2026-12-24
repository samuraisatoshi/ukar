package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/memory"
)

var _ memory.ActivationLogger = (*PgActivationLogRepo)(nil)

// PgActivationLogRepo records KB activation events for Hebbian learning signals.
type PgActivationLogRepo struct {
	pool *pgxpool.Pool
}

// NewPgActivationLogRepo returns a repo backed by pool.
func NewPgActivationLogRepo(pool *pgxpool.Pool) *PgActivationLogRepo {
	return &PgActivationLogRepo{pool: pool}
}

// Log inserts an activation event; sets ID and CreatedAt if empty.
func (r *PgActivationLogRepo) Log(ctx context.Context, e *memory.ActivationEvent) error {
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	if e.Outcome == "" {
		e.Outcome = "inconclusive"
	}
	const q = `
INSERT INTO kb_activation_log (id, session_id, card_id, kb_entry_ids, outcome, created_at)
VALUES ($1, $2, $3, $4, $5, $6)`
	_, err := r.pool.Exec(ctx, q,
		e.ID, nilIfEmpty(e.SessionID), nilIfEmpty(e.CardID),
		e.KBEntryIDs, e.Outcome, e.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("pg_activation_log_repo: log: %w", err)
	}
	return nil
}
