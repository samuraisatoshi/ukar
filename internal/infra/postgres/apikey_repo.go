package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
)

// PgAPIKeyRepo implements rbac.APIKeyRepository over PostgreSQL.
type PgAPIKeyRepo struct {
	pool *pgxpool.Pool
}

// NewPgAPIKeyRepo constructs a PgAPIKeyRepo using pool.
func NewPgAPIKeyRepo(pool *pgxpool.Pool) *PgAPIKeyRepo {
	return &PgAPIKeyRepo{pool: pool}
}

// Create inserts a new hashed API key row.
func (r *PgAPIKeyRepo) Create(ctx context.Context, key rbac.APIKey) error {
	ws := key.AllowedWorkspaces
	if ws == nil {
		ws = []string{}
	}
	profiles := key.AllowedProfiles
	if profiles == nil {
		profiles = []string{}
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO mcp_api_keys (id, name, key_prefix, key_hash, allowed_workspaces, allowed_profiles, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		key.ID, key.Name, key.KeyPrefix, key.KeyHash, ws, profiles, key.CreatedAt, key.ExpiresAt,
	)
	if err != nil {
		return fmt.Errorf("postgres: insert api key: %w", err)
	}
	return nil
}

// FindByHash looks up one API key by its SHA-256 hex digest.
func (r *PgAPIKeyRepo) FindByHash(ctx context.Context, hash string) (rbac.APIKey, bool, error) {
	var k rbac.APIKey
	err := r.pool.QueryRow(ctx, `
		SELECT id, name, key_prefix, key_hash, allowed_workspaces, allowed_profiles, created_at, expires_at, revoked_at, last_used_at
		FROM mcp_api_keys
		WHERE key_hash = $1`, hash,
	).Scan(&k.ID, &k.Name, &k.KeyPrefix, &k.KeyHash, &k.AllowedWorkspaces, &k.AllowedProfiles, &k.CreatedAt, &k.ExpiresAt, &k.RevokedAt, &k.LastUsedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return rbac.APIKey{}, false, nil
	}
	if err != nil {
		return rbac.APIKey{}, false, fmt.Errorf("postgres: find api key by hash: %w", err)
	}
	return k, true, nil
}

// List returns all API key records ordered newest first.
func (r *PgAPIKeyRepo) List(ctx context.Context) ([]rbac.APIKey, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, name, key_prefix, allowed_workspaces, allowed_profiles, created_at, expires_at, revoked_at, last_used_at
		FROM mcp_api_keys
		ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("postgres: list api keys: %w", err)
	}
	defer rows.Close()

	out := make([]rbac.APIKey, 0)
	for rows.Next() {
		var k rbac.APIKey
		if err := rows.Scan(&k.ID, &k.Name, &k.KeyPrefix, &k.AllowedWorkspaces, &k.AllowedProfiles, &k.CreatedAt, &k.ExpiresAt, &k.RevokedAt, &k.LastUsedAt); err != nil {
			return nil, fmt.Errorf("postgres: scan api key: %w", err)
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// Revoke sets revoked_at on an active API key row.
func (r *PgAPIKeyRepo) Revoke(ctx context.Context, id string, at time.Time) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE mcp_api_keys
		SET revoked_at = $2
		WHERE id = $1 AND revoked_at IS NULL`, id, at)
	if err != nil {
		return false, fmt.Errorf("postgres: revoke api key: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// TouchLastUsed records the most recent successful authentication timestamp.
func (r *PgAPIKeyRepo) TouchLastUsed(ctx context.Context, id string, at time.Time) error {
	_, err := r.pool.Exec(ctx, `UPDATE mcp_api_keys SET last_used_at = $2 WHERE id = $1`, id, at)
	return err
}
