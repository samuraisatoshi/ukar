package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
)

var _ envsnap.EnvMergeResolutionRepo = (*PgEnvMergeResolutionRepo)(nil)

// PgEnvMergeResolutionRepo persists per-key merge resolutions for audit.
type PgEnvMergeResolutionRepo struct{ pool *pgxpool.Pool }

// NewPgEnvMergeResolutionRepo returns a PgEnvMergeResolutionRepo backed by pool.
func NewPgEnvMergeResolutionRepo(pool *pgxpool.Pool) *PgEnvMergeResolutionRepo {
	return &PgEnvMergeResolutionRepo{pool: pool}
}

// Save inserts all applied resolutions for a snapshot. Idempotent via ON CONFLICT DO NOTHING.
func (r *PgEnvMergeResolutionRepo) Save(
	ctx context.Context,
	snapshotHash envsnap.SnapshotHash,
	resolutions map[envsnap.EnvKey]string,
) error {
	if len(resolutions) == 0 {
		return nil
	}
	const q = `
INSERT INTO env_merge_resolutions (snapshot_hash, key, resolution)
VALUES ($1, $2, $3)
ON CONFLICT (snapshot_hash, key) DO NOTHING`

	for k, v := range resolutions {
		if _, err := r.pool.Exec(ctx, q, string(snapshotHash), string(k), v); err != nil {
			return fmt.Errorf("envmerge: save resolution key=%q: %w", k, err)
		}
	}
	return nil
}

// FindBySnapshot retrieves all merge resolutions for a snapshot hash.
func (r *PgEnvMergeResolutionRepo) FindBySnapshot(
	ctx context.Context,
	snapshotHash envsnap.SnapshotHash,
) (map[envsnap.EnvKey]string, error) {
	const q = `SELECT key, resolution FROM env_merge_resolutions WHERE snapshot_hash = $1`
	rows, err := r.pool.Query(ctx, q, string(snapshotHash))
	if err != nil {
		return nil, fmt.Errorf("envmerge: find by snapshot %q: %w", snapshotHash, err)
	}
	defer rows.Close()

	out := make(map[envsnap.EnvKey]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, fmt.Errorf("envmerge: scan: %w", err)
		}
		out[envsnap.EnvKey(k)] = v
	}
	return out, rows.Err()
}
