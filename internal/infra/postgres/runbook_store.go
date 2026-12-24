package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var _ runbook.RunbookStore = (*PgRunbookStore)(nil)

// PgRunbookStore implements runbook.RunbookStore using pgxpool.
type PgRunbookStore struct{ pool *pgxpool.Pool }

// NewPgRunbookStore returns a store backed by pool.
func NewPgRunbookStore(pool *pgxpool.Pool) *PgRunbookStore { return &PgRunbookStore{pool: pool} }

// Register upserts a runbook. On update it bumps the version and reactivates it.
func (s *PgRunbookStore) Register(ctx context.Context, r runbook.Runbook) (runbook.Runbook, error) {
	steps, err := json.Marshal(r.Steps)
	if err != nil {
		return runbook.Runbook{}, fmt.Errorf("pg_runbook: marshal steps: %w", err)
	}
	chain := []byte("[]")
	if len(r.Chain) > 0 {
		if chain, err = json.Marshal(r.Chain); err != nil {
			return runbook.Runbook{}, fmt.Errorf("pg_runbook: marshal chain: %w", err)
		}
	}
	const q = `
INSERT INTO runbooks (id, workspace_id, title, description, type, steps, chain, version, active)
VALUES ($1, $2, $3, $4, $5, $6, $7, 1, TRUE)
ON CONFLICT (workspace_id, id) DO UPDATE SET
    title=EXCLUDED.title, description=EXCLUDED.description, type=EXCLUDED.type,
    steps=EXCLUDED.steps, chain=EXCLUDED.chain,
    version=runbooks.version+1, active=TRUE, updated_at=now()
RETURNING version, active, created_at`
	out := r
	if err := s.pool.QueryRow(ctx, q,
		r.ID, r.WorkspaceID, r.Title, r.Description, string(r.Type), steps, chain,
	).Scan(&out.Version, &out.Active, &out.CreatedAt); err != nil {
		return runbook.Runbook{}, fmt.Errorf("pg_runbook: register id=%q: %w", r.ID, err)
	}
	return out, nil
}

// Get returns a runbook by workspace + id.
func (s *PgRunbookStore) Get(ctx context.Context, workspaceID, id string) (runbook.Runbook, error) {
	const q = `SELECT id, workspace_id, title, description, type, steps, chain, version, active, created_at
	           FROM runbooks WHERE workspace_id=$1 AND id=$2`
	r, err := scanRunbook(s.pool.QueryRow(ctx, q, workspaceID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return runbook.Runbook{}, runbook.ErrRunbookNotFound
	}
	if err != nil {
		return runbook.Runbook{}, fmt.Errorf("pg_runbook: get id=%q: %w", id, err)
	}
	return r, nil
}

// List returns runbooks for a workspace, optionally only active ones.
func (s *PgRunbookStore) List(ctx context.Context, workspaceID string, activeOnly bool) ([]runbook.Runbook, error) {
	q := `SELECT id, workspace_id, title, description, type, steps, chain, version, active, created_at
	      FROM runbooks WHERE workspace_id=$1`
	if activeOnly {
		q += ` AND active=TRUE`
	}
	q += ` ORDER BY id ASC`
	rows, err := s.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_runbook: list ws=%q: %w", workspaceID, err)
	}
	defer rows.Close()
	var out []runbook.Runbook
	for rows.Next() {
		r, err := scanRunbook(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_runbook: scan: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Deactivate soft-deletes a runbook.
func (s *PgRunbookStore) Deactivate(ctx context.Context, workspaceID, id string) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE runbooks SET active=FALSE, updated_at=now() WHERE workspace_id=$1 AND id=$2`,
		workspaceID, id)
	if err != nil {
		return fmt.Errorf("pg_runbook: deactivate id=%q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return runbook.ErrRunbookNotFound
	}
	return nil
}

// Delete physically removes a runbook. Returns ErrRunbookNotFound if absent.
func (s *PgRunbookStore) Delete(ctx context.Context, workspaceID, id string) error {
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM runbooks WHERE workspace_id=$1 AND id=$2`, workspaceID, id)
	if err != nil {
		return fmt.Errorf("pg_runbook: delete id=%q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return runbook.ErrRunbookNotFound
	}
	return nil
}

type runbookRowScanner interface{ Scan(dest ...any) error }

func scanRunbook(row runbookRowScanner) (runbook.Runbook, error) {
	var r runbook.Runbook
	var steps, chain []byte
	var typ string
	if err := row.Scan(&r.ID, &r.WorkspaceID, &r.Title, &r.Description, &typ,
		&steps, &chain, &r.Version, &r.Active, &r.CreatedAt); err != nil {
		return runbook.Runbook{}, err
	}
	r.Type = runbook.RunbookType(typ)
	if len(steps) > 0 {
		if err := json.Unmarshal(steps, &r.Steps); err != nil {
			return runbook.Runbook{}, fmt.Errorf("unmarshal steps: %w", err)
		}
	}
	if len(chain) > 0 {
		if err := json.Unmarshal(chain, &r.Chain); err != nil {
			return runbook.Runbook{}, fmt.Errorf("unmarshal chain: %w", err)
		}
	}
	return r, nil
}
