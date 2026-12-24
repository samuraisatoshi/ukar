package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// Compile-time assertion — PgDeployManifestRepo must satisfy deploy.ManifestRepo.
var _ deploy.ManifestRepo = (*PgDeployManifestRepo)(nil)

// PgDeployManifestRepo is the pgx/v5 adapter for deploy.ManifestRepo. Manifests
// are serialised as JSONB in the payload column. The repo is workspace-scoped at
// construction; every query filters or stamps with that workspace_id. All SQL is
// fully parameterised (OWASP SQL-injection prevention).
type PgDeployManifestRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgDeployManifestRepo returns a manifest repo bound to workspaceID and backed
// by pool. The caller owns the pool lifetime.
func NewPgDeployManifestRepo(pool *pgxpool.Pool, workspaceID string) *PgDeployManifestRepo {
	return &PgDeployManifestRepo{pool: pool, workspaceID: workspaceID}
}

// SaveManifest upserts a manifest keyed by (workspace_id, service, env). The
// entire Manifest value is serialised to JSONB. updated_at is set to the current
// wall-clock time supplied by the adapter.
func (r *PgDeployManifestRepo) SaveManifest(ctx context.Context, m deploy.Manifest) error {
	payload, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("pg_deploy_manifest_repo: marshal service=%q env=%q: %w", m.Service, m.Env, err)
	}

	const q = `
INSERT INTO deploy_manifests (workspace_id, service, env, payload, updated_at)
VALUES ($1,$2,$3,$4,$5)
ON CONFLICT (workspace_id, service, env) DO UPDATE SET
    payload=EXCLUDED.payload,
    updated_at=EXCLUDED.updated_at`

	if _, err := r.pool.Exec(ctx, q,
		r.workspaceID, m.Service, string(m.Env), payload, time.Now().UTC(),
	); err != nil {
		return fmt.Errorf("pg_deploy_manifest_repo: save service=%q env=%q: %w", m.Service, m.Env, err)
	}
	return nil
}

// GetManifest returns the manifest for the given (service, env) pair, or
// deploy.ErrNotFound when absent.
func (r *PgDeployManifestRepo) GetManifest(ctx context.Context, service string, env deploy.Env) (deploy.Manifest, error) {
	const q = `
SELECT payload FROM deploy_manifests
WHERE workspace_id=$1 AND service=$2 AND env=$3`

	var raw []byte
	err := r.pool.QueryRow(ctx, q, r.workspaceID, service, string(env)).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return deploy.Manifest{}, deploy.ErrNotFound
	}
	if err != nil {
		return deploy.Manifest{}, fmt.Errorf("pg_deploy_manifest_repo: get service=%q env=%q: %w", service, env, err)
	}
	return unmarshalManifest(raw)
}

// ListManifests returns all manifests for the workspace. When env is non-empty the
// result is restricted to that environment; a zero env returns all environments.
func (r *PgDeployManifestRepo) ListManifests(ctx context.Context, env deploy.Env) ([]deploy.Manifest, error) {
	var (
		q    string
		args []any
	)
	if env == "" {
		q = `SELECT payload FROM deploy_manifests WHERE workspace_id=$1 ORDER BY service, env`
		args = []any{r.workspaceID}
	} else {
		q = `SELECT payload FROM deploy_manifests WHERE workspace_id=$1 AND env=$2 ORDER BY service`
		args = []any{r.workspaceID, string(env)}
	}

	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("pg_deploy_manifest_repo: list env=%q: %w", env, err)
	}
	defer rows.Close()

	out := make([]deploy.Manifest, 0)
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("pg_deploy_manifest_repo: scan list: %w", err)
		}
		m, err := unmarshalManifest(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// DeleteManifest removes the manifest for service+env in this repo's workspace.
// Deleting a missing manifest is a no-op.
func (r *PgDeployManifestRepo) DeleteManifest(ctx context.Context, service string, env deploy.Env) error {
	const q = `DELETE FROM deploy_manifests WHERE workspace_id=$1 AND service=$2 AND env=$3`
	if _, err := r.pool.Exec(ctx, q, r.workspaceID, service, string(env)); err != nil {
		return fmt.Errorf("pg_deploy_manifest_repo: delete service=%q env=%q: %w", service, env, err)
	}
	return nil
}

// unmarshalManifest deserialises a JSONB payload into a Manifest value.
func unmarshalManifest(raw []byte) (deploy.Manifest, error) {
	var m deploy.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return deploy.Manifest{}, fmt.Errorf("pg_deploy_manifest_repo: unmarshal payload: %w", err)
	}
	return m, nil
}
