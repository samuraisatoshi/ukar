package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/catalog"
)

// Compile-time assertion — PgCatalogRepo must satisfy the CatalogRepo port.
var _ catalog.CatalogRepo = (*PgCatalogRepo)(nil)

// PgCatalogRepo is the pgx/v5 adapter for catalog.CatalogRepo backed by the
// iac_catalog table. It is scoped to a single workspace supplied at construction.
//
// All SQL is fully parameterised (no user-data string concatenation) per OWASP
// SQL-injection prevention guidelines.
type PgCatalogRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgCatalogRepo returns a catalog repo bound to workspaceID backed by pool.
// The caller owns the pool lifetime.
func NewPgCatalogRepo(pool *pgxpool.Pool, workspaceID string) *PgCatalogRepo {
	return &PgCatalogRepo{pool: pool, workspaceID: workspaceID}
}

// ---------------------------------------------------------------------------
// CatalogRepo
// ---------------------------------------------------------------------------

// Get returns the CatalogEntry identified by id, or catalog.ErrNotFound.
func (r *PgCatalogRepo) Get(ctx context.Context, id string) (catalog.CatalogEntry, error) {
	const q = `
SELECT id, workspace_id, type, name, env, service,
       description, owner, justification, sensitive, lifecycle,
       created_at, updated_at
FROM   iac_catalog
WHERE  id=$1 AND workspace_id=$2`

	e, err := scanCatalogEntry(r.pool.QueryRow(ctx, q, id, r.workspaceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.CatalogEntry{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.CatalogEntry{}, fmt.Errorf("pg_catalog_repo: get id=%q: %w", id, err)
	}
	return e, nil
}

// GetByKey returns the entry for the (name, env, service) natural key, or catalog.ErrNotFound.
func (r *PgCatalogRepo) GetByKey(
	ctx context.Context, name string, env catalog.CatalogEnv, service string,
) (catalog.CatalogEntry, error) {
	const q = `
SELECT id, workspace_id, type, name, env, service,
       description, owner, justification, sensitive, lifecycle,
       created_at, updated_at
FROM   iac_catalog
WHERE  workspace_id=$1 AND name=$2 AND env=$3 AND service=$4`

	e, err := scanCatalogEntry(r.pool.QueryRow(ctx, q, r.workspaceID, name, string(env), service))
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.CatalogEntry{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.CatalogEntry{}, fmt.Errorf("pg_catalog_repo: get-by-key name=%q env=%q service=%q: %w",
			name, env, service, err)
	}
	return e, nil
}

// List returns all entries that match the non-zero fields of f, ordered by name.
func (r *PgCatalogRepo) List(ctx context.Context, f catalog.Filter) ([]catalog.CatalogEntry, error) {
	base := `
SELECT id, workspace_id, type, name, env, service,
       description, owner, justification, sensitive, lifecycle,
       created_at, updated_at
FROM   iac_catalog
WHERE  workspace_id=$1`

	args := []any{r.workspaceID}
	var conds strings.Builder

	if f.Type != "" {
		args = append(args, string(f.Type))
		fmt.Fprintf(&conds, " AND type=$%d", len(args))
	}
	if f.Env != "" {
		args = append(args, string(f.Env))
		fmt.Fprintf(&conds, " AND env=$%d", len(args))
	}
	if f.Service != "" {
		args = append(args, f.Service)
		fmt.Fprintf(&conds, " AND service=$%d", len(args))
	}
	if f.Lifecycle != "" {
		args = append(args, string(f.Lifecycle))
		fmt.Fprintf(&conds, " AND lifecycle=$%d", len(args))
	}

	q := base + conds.String() + " ORDER BY name"

	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("pg_catalog_repo: list: %w", err)
	}
	defer rows.Close()

	out := make([]catalog.CatalogEntry, 0)
	for rows.Next() {
		e, err := scanCatalogEntry(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_catalog_repo: list scan: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Upsert creates or updates a CatalogEntry (idempotent on workspace+type+name+env+service).
func (r *PgCatalogRepo) Upsert(ctx context.Context, e catalog.CatalogEntry) error {
	const q = `
INSERT INTO iac_catalog
    (workspace_id, type, name, env, service,
     description, owner, justification, sensitive, lifecycle, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
ON CONFLICT (workspace_id, type, name, env, service) DO UPDATE SET
    description   = EXCLUDED.description,
    owner         = EXCLUDED.owner,
    justification = EXCLUDED.justification,
    sensitive     = EXCLUDED.sensitive,
    lifecycle     = EXCLUDED.lifecycle,
    updated_at    = EXCLUDED.updated_at`

	if _, err := r.pool.Exec(ctx, q,
		r.workspaceID,
		string(e.Type), e.Name, string(e.Env), e.Service,
		e.Description, e.Owner, e.Justification,
		e.Sensitive, string(e.Lifecycle),
		time.Now().UTC(),
	); err != nil {
		return fmt.Errorf("pg_catalog_repo: upsert name=%q env=%q service=%q: %w",
			e.Name, e.Env, e.Service, err)
	}
	return nil
}

// Delete removes the CatalogEntry identified by id, or catalog.ErrNotFound.
func (r *PgCatalogRepo) Delete(ctx context.Context, id string) error {
	const q = `DELETE FROM iac_catalog WHERE id=$1 AND workspace_id=$2`
	tag, err := r.pool.Exec(ctx, q, id, r.workspaceID)
	if err != nil {
		return fmt.Errorf("pg_catalog_repo: delete id=%q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return catalog.ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// scanCatalogEntry reads one CatalogEntry row from a pgx row scanner.
func scanCatalogEntry(s rowScanner) (catalog.CatalogEntry, error) {
	var (
		id, workspaceID, typ, name, env, service string
		description, owner, justification         string
		sensitive                                 bool
		lifecycle                                 string
		createdAt, updatedAt                      time.Time
	)
	if err := s.Scan(
		&id, &workspaceID, &typ, &name, &env, &service,
		&description, &owner, &justification,
		&sensitive, &lifecycle,
		&createdAt, &updatedAt,
	); err != nil {
		return catalog.CatalogEntry{}, err
	}
	return catalog.CatalogEntry{
		ID:            id,
		Type:          catalog.CatalogEntryType(typ),
		Name:          name,
		Env:           catalog.CatalogEnv(env),
		Service:       service,
		Description:   description,
		Owner:         owner,
		Justification: justification,
		Sensitive:     sensitive,
		Lifecycle:     catalog.CatalogLifecycle(lifecycle),
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
	}, nil
}
