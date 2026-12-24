package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
)

// Compile-time assertion: PgManifestArchive must satisfy depapp.ManifestArchive.
var _ depapp.ManifestArchive = (*PgManifestArchive)(nil)

// ErrArchiveRecordInvalid is returned when a record has no workspace, service or env.
var ErrArchiveRecordInvalid = errors.New("pg_deploy_manifest_archive: record needs a workspace, a service and an env")

// PgManifestArchive is the pgx/v5 adapter of the archive of retired manifests (migration 0152).
// It only inserts: no method reads, changes or deletes a row. Spec: 11-Domain-Reference/CD-DEPLOY-MANIFEST-RETIRE-spec.
type PgManifestArchive struct {
	pool *pgxpool.Pool
}

// NewPgManifestArchive returns an archive backed by pool. The caller owns the pool lifetime.
func NewPgManifestArchive(pool *pgxpool.Pool) *PgManifestArchive {
	return &PgManifestArchive{pool: pool}
}

// ArchiveManifest stores the full manifest, with its secret references, in a new row and returns
// the id of the row. The payload is json.Marshal of the manifest, as deploy_manifests stores it.
func (a *PgManifestArchive) ArchiveManifest(ctx context.Context, rec depapp.ArchiveRecord) (string, error) {
	if rec.WorkspaceID == "" || rec.Manifest.Service == "" || rec.Manifest.Env == "" {
		return "", ErrArchiveRecordInvalid
	}
	if a.pool == nil {
		return "", errors.New("pg_deploy_manifest_archive: no pool")
	}
	payload, err := json.Marshal(rec.Manifest)
	if err != nil {
		return "", fmt.Errorf("pg_deploy_manifest_archive: marshal service=%q env=%q: %w", rec.Manifest.Service, rec.Manifest.Env, err)
	}
	const q = `
INSERT INTO deploy_manifest_archive (workspace_id, service, env, payload, reason, actor)
VALUES ($1,$2,$3,$4,$5,$6)
RETURNING id::text`
	var id string
	if err := a.pool.QueryRow(ctx, q,
		rec.WorkspaceID, rec.Manifest.Service, string(rec.Manifest.Env), payload, rec.Reason, rec.Actor,
	).Scan(&id); err != nil {
		return "", fmt.Errorf("pg_deploy_manifest_archive: insert service=%q env=%q: %w", rec.Manifest.Service, rec.Manifest.Env, err)
	}
	return id, nil
}
