package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion: PgDomainRootRepo must implement domainmap.DomainRootRepo.
var _ domainmap.DomainRootRepo = (*PgDomainRootRepo)(nil)

// PgDomainRootRepo is a Postgres-backed implementation of
// domainmap.DomainRootRepo. There is at most one row per (workspace_id,
// name) — that composite pair is the primary key in dm_domain_roots
// (EP-DOMAINMAP-MULTI-ROOT, migration 0118).
type PgDomainRootRepo struct {
	pool *pgxpool.Pool
}

// NewPgDomainRootRepo returns a PgDomainRootRepo backed by the supplied pool.
// The caller owns the pool lifetime; Close is not called by this repo.
func NewPgDomainRootRepo(pool *pgxpool.Pool) *PgDomainRootRepo {
	return &PgDomainRootRepo{pool: pool}
}

// Add inserts or replaces the DomainRoot for (r.WorkspaceID, r.Name).
func (r *PgDomainRootRepo) Add(ctx context.Context, root domainmap.DomainRoot) error {
	const q = `
INSERT INTO dm_domain_roots (workspace_id, name, path, language, created_at)
VALUES ($1, $2, $3, $4, now())
ON CONFLICT (workspace_id, name) DO UPDATE
    SET path     = EXCLUDED.path,
        language = EXCLUDED.language`

	if _, err := r.pool.Exec(ctx, q, root.WorkspaceID, root.Name, root.Path, root.Language); err != nil {
		return fmt.Errorf("pg_domain_root: add %q/%q: %w", root.WorkspaceID, root.Name, err)
	}
	return nil
}

// List retrieves every DomainRoot registered for workspaceID. Returns an
// empty, non-nil slice — never ErrNotFound — when none are registered.
func (r *PgDomainRootRepo) List(ctx context.Context, workspaceID string) ([]domainmap.DomainRoot, error) {
	const q = `
SELECT name, path, language
FROM   dm_domain_roots
WHERE  workspace_id = $1
ORDER BY name`

	rows, err := r.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_domain_root: list %q: %w", workspaceID, err)
	}
	defer rows.Close()

	roots := make([]domainmap.DomainRoot, 0)
	for rows.Next() {
		var name, path, language string
		if err := rows.Scan(&name, &path, &language); err != nil {
			return nil, fmt.Errorf("pg_domain_root: scan %q: %w", workspaceID, err)
		}
		roots = append(roots, domainmap.DomainRoot{
			WorkspaceID: workspaceID,
			Name:        name,
			Path:        path,
			Language:    language,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pg_domain_root: rows %q: %w", workspaceID, err)
	}
	return roots, nil
}

// Remove deletes the DomainRoot named name for workspaceID. Returns
// domainmap.ErrNotFound if no such DomainRoot is registered.
func (r *PgDomainRootRepo) Remove(ctx context.Context, workspaceID, name string) error {
	const q = `DELETE FROM dm_domain_roots WHERE workspace_id = $1 AND name = $2`

	tag, err := r.pool.Exec(ctx, q, workspaceID, name)
	if err != nil {
		return fmt.Errorf("pg_domain_root: remove %q/%q: %w", workspaceID, name, err)
	}
	if tag.RowsAffected() == 0 {
		return domainmap.ErrNotFound
	}
	return nil
}
