package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// PgScopeStampReader implements domainmap.ScopeStampReader on dm_scope_state. It reads
// without locks: the answer informs the index, nothing is removed on its strength.
type PgScopeStampReader struct {
	pool *pgxpool.Pool
}

var _ domainmap.ScopeStampReader = (*PgScopeStampReader)(nil)

// NewPgScopeStampReader returns a reader; the caller owns the pool.
func NewPgScopeStampReader(pool *pgxpool.Pool) *PgScopeStampReader {
	return &PgScopeStampReader{pool: pool}
}

// ListStamped returns every stored layer of workspaceID with the time of its last analysis.
func (r *PgScopeStampReader) ListStamped(ctx context.Context, workspaceID string) ([]domainmap.StampedScope, error) {
	states, err := orphanLoadScopes(ctx, r.pool, workspaceID, false)
	if err != nil {
		return nil, fmt.Errorf("pg_scope_stamp_reader: list layers ws=%q: %w", workspaceID, err)
	}
	return states, nil
}
