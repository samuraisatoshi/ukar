package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

// PgContractDependentRepository is the PostgreSQL implementation of
// domain.ContractDependentRepository (EP-CONTRACT-GOV).
type PgContractDependentRepository struct {
	pool *pgxpool.Pool
}

var _ domain.ContractDependentRepository = (*PgContractDependentRepository)(nil)

// NewPgContractDependentRepository returns a repository backed by pool. The
// caller must have already applied migration 0112_contracts.
func NewPgContractDependentRepository(pool *pgxpool.Pool) *PgContractDependentRepository {
	return &PgContractDependentRepository{pool: pool}
}

// Add registers d. Idempotent: ON CONFLICT DO NOTHING — registering the same
// (contract_id, dependent_workspace_id, dependent_domain) triple again does
// not duplicate the row or error. A workspace may legitimately appear more
// than once per contract under different domains (CD-CONTRACT-DOMAIN-REF).
func (r *PgContractDependentRepository) Add(ctx context.Context, d domain.ContractDependent) error {
	const q = `
		INSERT INTO contract_dependents (contract_id, dependent_workspace_id, dependent_domain, registered_at)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (contract_id, dependent_workspace_id, dependent_domain) DO NOTHING`
	_, err := r.pool.Exec(ctx, q, d.ContractID, d.DependentWorkspaceID, d.DependentDomain, d.RegisteredAt)
	if err != nil {
		return fmt.Errorf("contract_dependent.pg: add: %w", err)
	}
	return nil
}

// Remove un-registers the (dependentWorkspaceID, dependentDomain) pair from
// contractID. Idempotent: a non-existent triple is a no-op.
func (r *PgContractDependentRepository) Remove(ctx context.Context, contractID, dependentWorkspaceID, dependentDomain string) error {
	_, err := r.pool.Exec(ctx,
		"DELETE FROM contract_dependents WHERE contract_id = $1 AND dependent_workspace_id = $2 AND dependent_domain = $3",
		contractID, dependentWorkspaceID, dependentDomain,
	)
	if err != nil {
		return fmt.Errorf("contract_dependent.pg: remove: %w", err)
	}
	return nil
}

// ListByContract returns every dependent registered for contractID.
func (r *PgContractDependentRepository) ListByContract(ctx context.Context, contractID string) ([]domain.ContractDependent, error) {
	const q = `
		SELECT contract_id, dependent_workspace_id, dependent_domain, registered_at
		  FROM contract_dependents WHERE contract_id = $1 ORDER BY registered_at ASC`
	return queryContractDependents(ctx, r.pool, q, contractID)
}

// ListByDependent returns every contract dependentWorkspaceID depends on
// (across every domain it consumes from).
func (r *PgContractDependentRepository) ListByDependent(ctx context.Context, dependentWorkspaceID string) ([]domain.ContractDependent, error) {
	const q = `
		SELECT contract_id, dependent_workspace_id, dependent_domain, registered_at
		  FROM contract_dependents WHERE dependent_workspace_id = $1 ORDER BY registered_at ASC`
	return queryContractDependents(ctx, r.pool, q, dependentWorkspaceID)
}

func queryContractDependents(ctx context.Context, pool *pgxpool.Pool, q string, arg string) ([]domain.ContractDependent, error) {
	rows, err := pool.Query(ctx, q, arg)
	if err != nil {
		return nil, fmt.Errorf("contract_dependent.pg: query: %w", err)
	}
	defer rows.Close()
	var out []domain.ContractDependent
	for rows.Next() {
		var d domain.ContractDependent
		if err := rows.Scan(&d.ContractID, &d.DependentWorkspaceID, &d.DependentDomain, &d.RegisteredAt); err != nil {
			return nil, fmt.Errorf("contract_dependent.pg: query scan: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
