package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion: PgContractRepo must implement domainmap.ContractRepo.
var _ domainmap.ContractRepo = (*PgContractRepo)(nil)

// PgContractRepo is a pgx-backed implementation of domainmap.ContractRepo.
// All SQL uses parametrized queries (OWASP — no string concatenation).
type PgContractRepo struct {
	pool *pgxpool.Pool
}

// NewContractRepo returns a PgContractRepo backed by pool.
// The caller owns the pool lifetime; the repo does not call pool.Close.
func NewContractRepo(pool *pgxpool.Pool) *PgContractRepo {
	return &PgContractRepo{pool: pool}
}

// Get retrieves the Contract identified by (id, workspaceID).
// Returns domainmap.ErrNotFound when no matching record exists.
func (r *PgContractRepo) Get(ctx context.Context, id, workspaceID string) (domainmap.Contract, error) {
	const q = `
SELECT id, workspace_id, name, interface_fqn, metadata
FROM dm_contracts
WHERE id = $1 AND workspace_id = $2`

	var (
		c        domainmap.Contract
		metaJSON []byte
	)
	err := r.pool.QueryRow(ctx, q, id, workspaceID).Scan(
		&c.ID, &c.WorkspaceID, &c.Name, &c.InterfaceFQN, &metaJSON,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainmap.Contract{}, domainmap.ErrNotFound
	}
	if err != nil {
		return domainmap.Contract{}, fmt.Errorf("contract repo: get id=%q: %w", id, err)
	}
	if err := json.Unmarshal(metaJSON, &c.Metadata); err != nil {
		return domainmap.Contract{}, fmt.Errorf("contract repo: unmarshal metadata id=%q: %w", id, err)
	}
	return c, nil
}

// List returns all contracts for the given workspace in implementation-defined
// order. Returns an empty (non-nil) slice when the workspace has no contracts.
func (r *PgContractRepo) List(ctx context.Context, workspaceID string) ([]domainmap.Contract, error) {
	const q = `
SELECT id, workspace_id, name, interface_fqn, metadata
FROM dm_contracts
WHERE workspace_id = $1`

	rows, err := r.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("contract repo: list: %w", err)
	}
	defer rows.Close()

	out := make([]domainmap.Contract, 0)
	for rows.Next() {
		var (
			c        domainmap.Contract
			metaJSON []byte
		)
		if err := rows.Scan(&c.ID, &c.WorkspaceID, &c.Name, &c.InterfaceFQN, &metaJSON); err != nil {
			return nil, fmt.Errorf("contract repo: list scan: %w", err)
		}
		if err := json.Unmarshal(metaJSON, &c.Metadata); err != nil {
			return nil, fmt.Errorf("contract repo: list unmarshal metadata id=%q: %w", c.ID, err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("contract repo: list rows: %w", err)
	}
	return out, nil
}

// Save inserts or replaces the contract. Upsert key is id (PRIMARY KEY);
// workspace_id, name, interface_fqn, and metadata are all overwritten on
// conflict so callers may update any field by re-saving with the same ID.
func (r *PgContractRepo) Save(ctx context.Context, c domainmap.Contract) error {
	meta, err := contractMarshalMeta(c.Metadata)
	if err != nil {
		return err
	}

	const q = `
INSERT INTO dm_contracts (id, workspace_id, name, interface_fqn, metadata)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (id) DO UPDATE
    SET workspace_id  = EXCLUDED.workspace_id,
        name          = EXCLUDED.name,
        interface_fqn = EXCLUDED.interface_fqn,
        metadata      = EXCLUDED.metadata`

	if _, err := r.pool.Exec(ctx, q,
		c.ID, c.WorkspaceID, c.Name, c.InterfaceFQN, meta,
	); err != nil {
		return fmt.Errorf("contract repo: save id=%q: %w", c.ID, err)
	}
	return nil
}

// Delete removes the contract identified by (id, workspaceID).
// It is not an error to delete a non-existent contract.
func (r *PgContractRepo) Delete(ctx context.Context, id, workspaceID string) error {
	const q = `DELETE FROM dm_contracts WHERE id = $1 AND workspace_id = $2`
	if _, err := r.pool.Exec(ctx, q, id, workspaceID); err != nil {
		return fmt.Errorf("contract repo: delete id=%q: %w", id, err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Package-internal helper
// ---------------------------------------------------------------------------

// contractMarshalMeta converts a map[string]string to JSONB bytes.
// A nil map is marshalled to "{}".
func contractMarshalMeta(m map[string]string) ([]byte, error) {
	if m == nil {
		return []byte("{}"), nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("contract repo: marshal metadata: %w", err)
	}
	return b, nil
}
