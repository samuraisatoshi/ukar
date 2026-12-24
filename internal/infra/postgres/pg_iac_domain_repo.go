package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// Compile-time assertion — PgIaCDomainRepo must satisfy the DomainRepo port.
var _ iac.DomainRepo = (*PgIaCDomainRepo)(nil)

// PgIaCDomainRepo is the pgx/v5 adapter for iac.DomainRepo backed by the
// iac_domains and iac_resources tables. It is scoped to a single workspace
// supplied at construction.
//
// Save persists the domain aggregate and its resources atomically inside a
// transaction: it upserts the iac_domains row, then replaces all child rows
// in iac_resources (delete + insert). depends_on is persisted as a JSONB
// array of domain name strings.
//
// All SQL is fully parameterised (no user-data string concatenation) per OWASP
// SQL-injection prevention guidelines.
type PgIaCDomainRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgIaCDomainRepo returns a domain repo bound to workspaceID backed by pool.
// The caller owns the pool lifetime.
func NewPgIaCDomainRepo(pool *pgxpool.Pool, workspaceID string) *PgIaCDomainRepo {
	return &PgIaCDomainRepo{pool: pool, workspaceID: workspaceID}
}

// ---------------------------------------------------------------------------
// DomainRepo
// ---------------------------------------------------------------------------

// Get returns the IaCDomain by name (including its Resources), or iac.ErrNotFound.
func (r *PgIaCDomainRepo) Get(ctx context.Context, name string) (iac.IaCDomain, error) {
	const q = `
SELECT name, status, depends_on, description, owner, justification
FROM   iac_domains
WHERE  workspace_id=$1 AND name=$2`

	d, err := scanIaCDomain(r.pool.QueryRow(ctx, q, r.workspaceID, name))
	if errors.Is(err, pgx.ErrNoRows) {
		return iac.IaCDomain{}, iac.ErrNotFound
	}
	if err != nil {
		return iac.IaCDomain{}, fmt.Errorf("pg_iac_domain_repo: get name=%q: %w", name, err)
	}

	resources, err := r.loadResources(ctx, name)
	if err != nil {
		return iac.IaCDomain{}, err
	}
	d.Resources = resources
	return d, nil
}

// List returns all IaC domains for the workspace, each hydrated with Resources.
func (r *PgIaCDomainRepo) List(ctx context.Context) ([]iac.IaCDomain, error) {
	const q = `
SELECT name, status, depends_on, description, owner, justification
FROM   iac_domains
WHERE  workspace_id=$1
ORDER  BY name`

	rows, err := r.pool.Query(ctx, q, r.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_iac_domain_repo: list: %w", err)
	}

	domains := make([]iac.IaCDomain, 0)
	for rows.Next() {
		d, err := scanIaCDomain(rows)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("pg_iac_domain_repo: scan: %w", err)
		}
		domains = append(domains, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range domains {
		res, err := r.loadResources(ctx, domains[i].Name)
		if err != nil {
			return nil, err
		}
		domains[i].Resources = res
	}
	return domains, nil
}

// Save upserts the IaCDomain aggregate. Inside a single transaction it:
//  1. Upserts the iac_domains row (status, depends_on, updated_at).
//  2. Deletes all existing iac_resources rows for the domain.
//  3. Inserts the current Resources slice (attrs as JSONB).
func (r *PgIaCDomainRepo) Save(ctx context.Context, d iac.IaCDomain) error {
	deps := d.DependsOn
	if deps == nil {
		deps = []string{}
	}
	depsJSON, err := json.Marshal(deps)
	if err != nil {
		return fmt.Errorf("pg_iac_domain_repo: marshal depends_on name=%q: %w", d.Name, err)
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pg_iac_domain_repo: begin save name=%q: %w", d.Name, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op

	desc := d.Description
	if desc == "" {
		desc = "UNSET"
	}
	owner := d.Owner
	if owner == "" {
		owner = "UNSET"
	}
	justification := d.Justification
	if justification == "" {
		justification = "UNSET"
	}

	const upsertDomain = `
INSERT INTO iac_domains (workspace_id, name, status, depends_on, updated_at, description, owner, justification)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
ON CONFLICT (workspace_id, name) DO UPDATE SET
    status        = EXCLUDED.status,
    depends_on    = EXCLUDED.depends_on,
    updated_at    = EXCLUDED.updated_at,
    description   = EXCLUDED.description,
    owner         = EXCLUDED.owner,
    justification = EXCLUDED.justification`

	if _, err := tx.Exec(ctx, upsertDomain,
		r.workspaceID, d.Name, string(d.Status), depsJSON, time.Now().UTC(),
		desc, owner, justification,
	); err != nil {
		return fmt.Errorf("pg_iac_domain_repo: upsert domain name=%q: %w", d.Name, err)
	}

	if _, err := tx.Exec(ctx,
		`DELETE FROM iac_resources WHERE workspace_id=$1 AND domain=$2`,
		r.workspaceID, d.Name,
	); err != nil {
		return fmt.Errorf("pg_iac_domain_repo: clear resources name=%q: %w", d.Name, err)
	}

	for _, res := range d.Resources {
		attrsJSON, err := json.Marshal(res.Attrs)
		if err != nil {
			return fmt.Errorf("pg_iac_domain_repo: marshal attrs name=%q res=%q: %w", d.Name, res.Name, err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO iac_resources (workspace_id, domain, name, kind, attrs) VALUES ($1,$2,$3,$4,$5)`,
			r.workspaceID, d.Name, res.Name, string(res.Kind), attrsJSON,
		); err != nil {
			return fmt.Errorf("pg_iac_domain_repo: insert resource name=%q res=%q: %w", d.Name, res.Name, err)
		}
	}
	return tx.Commit(ctx)
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// loadResources queries iac_resources for the given domain, ordered by name.
func (r *PgIaCDomainRepo) loadResources(ctx context.Context, domain string) ([]iac.Resource, error) {
	const q = `
SELECT name, kind, attrs
FROM   iac_resources
WHERE  workspace_id=$1 AND domain=$2
ORDER  BY name`

	rows, err := r.pool.Query(ctx, q, r.workspaceID, domain)
	if err != nil {
		return nil, fmt.Errorf("pg_iac_domain_repo: load resources domain=%q: %w", domain, err)
	}
	defer rows.Close()

	out := make([]iac.Resource, 0)
	for rows.Next() {
		var (
			name, kind string
			attrsJSON  []byte
		)
		if err := rows.Scan(&name, &kind, &attrsJSON); err != nil {
			return nil, fmt.Errorf("pg_iac_domain_repo: scan resource domain=%q: %w", domain, err)
		}
		attrs, err := unmarshalMetadata(attrsJSON)
		if err != nil {
			return nil, fmt.Errorf("pg_iac_domain_repo: unmarshal attrs domain=%q res=%q: %w", domain, name, err)
		}
		out = append(out, iac.Resource{
			Kind:  iac.ResourceKind(kind),
			Name:  name,
			Attrs: attrs,
		})
	}
	return out, rows.Err()
}

// scanIaCDomain reads one IaCDomain row (without Resources) from a pgx row scanner.
func scanIaCDomain(s rowScanner) (iac.IaCDomain, error) {
	var (
		name, status                    string
		depsJSON                        []byte
		description, owner, justification string
	)
	if err := s.Scan(&name, &status, &depsJSON, &description, &owner, &justification); err != nil {
		return iac.IaCDomain{}, err
	}

	var deps []string
	if len(depsJSON) > 0 && string(depsJSON) != "null" {
		if err := json.Unmarshal(depsJSON, &deps); err != nil {
			return iac.IaCDomain{}, fmt.Errorf("pg_iac_domain_repo: unmarshal depends_on name=%q: %w", name, err)
		}
	}
	if deps == nil {
		deps = []string{}
	}

	return iac.IaCDomain{
		Name:          name,
		Status:        iac.DomainStatus(status),
		DependsOn:     deps,
		Description:   description,
		Owner:         owner,
		Justification: justification,
	}, nil
}
