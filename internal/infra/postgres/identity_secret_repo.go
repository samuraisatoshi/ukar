package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

var _ agentregistry.IdentitySecretStore = (*PgIdentitySecretRepo)(nil)

// PgIdentitySecretRepo implements agentregistry.IdentitySecretStore over the
// a2a_identity_secret table (CD-1272, migration 0111).
type PgIdentitySecretRepo struct{ pool *pgxpool.Pool }

// NewPgIdentitySecretRepo returns a repo backed by pool.
func NewPgIdentitySecretRepo(pool *pgxpool.Pool) *PgIdentitySecretRepo {
	return &PgIdentitySecretRepo{pool: pool}
}

// Get returns the credential for (workspaceID, alias) or ErrIdentitySecretNotFound.
func (r *PgIdentitySecretRepo) Get(ctx context.Context, workspaceID, alias string) (agentregistry.IdentitySecret, error) {
	const q = `SELECT workspace_id, alias, secret_hash, issued_at, rotates_at
	           FROM a2a_identity_secret WHERE workspace_id = $1 AND alias = $2`
	var s agentregistry.IdentitySecret
	err := r.pool.QueryRow(ctx, q, workspaceID, alias).
		Scan(&s.WorkspaceID, &s.Alias, &s.SecretHash, &s.IssuedAt, &s.RotatesAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return agentregistry.IdentitySecret{}, agentregistry.ErrIdentitySecretNotFound
	}
	if err != nil {
		return agentregistry.IdentitySecret{}, fmt.Errorf("a2a_identity_secret: get %q/%q: %w", workspaceID, alias, err)
	}
	return s, nil
}

// Put upserts the credential — a rotation overwrites the prior hash/deadline.
func (r *PgIdentitySecretRepo) Put(ctx context.Context, s agentregistry.IdentitySecret) error {
	const q = `INSERT INTO a2a_identity_secret (workspace_id, alias, secret_hash, issued_at, rotates_at)
	           VALUES ($1,$2,$3,$4,$5)
	           ON CONFLICT (workspace_id, alias)
	           DO UPDATE SET secret_hash = EXCLUDED.secret_hash,
	                         issued_at   = EXCLUDED.issued_at,
	                         rotates_at  = EXCLUDED.rotates_at`
	if _, err := r.pool.Exec(ctx, q, s.WorkspaceID, s.Alias, s.SecretHash, s.IssuedAt, s.RotatesAt); err != nil {
		return fmt.Errorf("a2a_identity_secret: put %q/%q: %w", s.WorkspaceID, s.Alias, err)
	}
	return nil
}

// Delete removes the credential. Idempotent.
func (r *PgIdentitySecretRepo) Delete(ctx context.Context, workspaceID, alias string) error {
	const q = `DELETE FROM a2a_identity_secret WHERE workspace_id = $1 AND alias = $2`
	if _, err := r.pool.Exec(ctx, q, workspaceID, alias); err != nil {
		return fmt.Errorf("a2a_identity_secret: delete %q/%q: %w", workspaceID, alias, err)
	}
	return nil
}
