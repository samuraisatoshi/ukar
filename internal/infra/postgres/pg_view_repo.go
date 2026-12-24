package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion: PgViewRepo must implement domainmap.ViewRepo.
var _ domainmap.ViewRepo = (*PgViewRepo)(nil)

// PgViewRepo is a pgx-backed implementation of domainmap.ViewRepo.
// The composite primary key is (workspace_id, name); Save performs an upsert
// on that key. All SQL uses parametrized queries (OWASP — no string
// concatenation).
type PgViewRepo struct {
	pool *pgxpool.Pool
}

// NewViewRepo returns a PgViewRepo backed by pool.
// The caller owns the pool lifetime; the repo does not call pool.Close.
func NewViewRepo(pool *pgxpool.Pool) *PgViewRepo {
	return &PgViewRepo{pool: pool}
}

// Get retrieves the DomainView identified by (name, workspaceID).
// Returns domainmap.ErrNotFound when no matching record exists.
func (r *PgViewRepo) Get(ctx context.Context, name, workspaceID string) (domainmap.DomainView, error) {
	const q = `
SELECT workspace_id, name, query
FROM dm_views
WHERE name = $1 AND workspace_id = $2`

	var v domainmap.DomainView
	err := r.pool.QueryRow(ctx, q, name, workspaceID).Scan(
		&v.WorkspaceID, &v.Name, &v.Query,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainmap.DomainView{}, domainmap.ErrNotFound
	}
	if err != nil {
		return domainmap.DomainView{}, fmt.Errorf("view repo: get name=%q: %w", name, err)
	}
	return v, nil
}

// List returns all DomainViews registered for the given workspace in
// implementation-defined order. Returns an empty (non-nil) slice when the
// workspace has no views.
func (r *PgViewRepo) List(ctx context.Context, workspaceID string) ([]domainmap.DomainView, error) {
	const q = `
SELECT workspace_id, name, query
FROM dm_views
WHERE workspace_id = $1`

	rows, err := r.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("view repo: list: %w", err)
	}
	defer rows.Close()

	out := make([]domainmap.DomainView, 0)
	for rows.Next() {
		var v domainmap.DomainView
		if err := rows.Scan(&v.WorkspaceID, &v.Name, &v.Query); err != nil {
			return nil, fmt.Errorf("view repo: list scan: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("view repo: list rows: %w", err)
	}
	return out, nil
}

// Save inserts or replaces the view. Upsert key is (workspace_id, name);
// the query field is overwritten on conflict so callers may update the query
// expression by re-saving with the same (workspace_id, name).
func (r *PgViewRepo) Save(ctx context.Context, v domainmap.DomainView) error {
	const q = `
INSERT INTO dm_views (workspace_id, name, query)
VALUES ($1, $2, $3)
ON CONFLICT (workspace_id, name) DO UPDATE
    SET query = EXCLUDED.query`

	if _, err := r.pool.Exec(ctx, q, v.WorkspaceID, v.Name, v.Query); err != nil {
		return fmt.Errorf("view repo: save name=%q: %w", v.Name, err)
	}
	return nil
}

// Delete removes the view identified by (name, workspaceID).
// It is not an error to delete a non-existent view.
func (r *PgViewRepo) Delete(ctx context.Context, name, workspaceID string) error {
	const q = `DELETE FROM dm_views WHERE name = $1 AND workspace_id = $2`
	if _, err := r.pool.Exec(ctx, q, name, workspaceID); err != nil {
		return fmt.Errorf("view repo: delete name=%q: %w", name, err)
	}
	return nil
}
