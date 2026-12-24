package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// defaultSnapshotSizeLimit is the entity/relation count ceiling used when no
// explicit limit is supplied to NewSnapshotRepo.
const defaultSnapshotSizeLimit = 5000

// compile-time assertion: PgSnapshotRepo must implement domainmap.SnapshotRepo.
var _ domainmap.SnapshotRepo = (*PgSnapshotRepo)(nil)

// PgSnapshotRepo is a pgx-backed implementation of domainmap.SnapshotRepo.
//
// Domain constraints enforced:
//   - Save never calls time.Now(); CreatedAt is persisted exactly as supplied.
//   - Save returns domainmap.ErrSnapshotTooLarge when EntityCount or
//     RelationCount exceeds sizeLimit and CountOnly is false.
//
// All SQL uses parametrized queries (OWASP — no string concatenation).
type PgSnapshotRepo struct {
	pool      *pgxpool.Pool
	sizeLimit int
}

// NewSnapshotRepo returns a PgSnapshotRepo backed by pool.
// sizeLimit is the maximum allowed EntityCount / RelationCount for full
// (CountOnly==false) snapshots; pass 0 to accept the default (5000).
func NewSnapshotRepo(pool *pgxpool.Pool, sizeLimit int) *PgSnapshotRepo {
	if sizeLimit <= 0 {
		sizeLimit = defaultSnapshotSizeLimit
	}
	return &PgSnapshotRepo{pool: pool, sizeLimit: sizeLimit}
}

// Get retrieves the Snapshot identified by (id, workspaceID).
// Returns domainmap.ErrNotFound when no matching record exists.
func (r *PgSnapshotRepo) Get(ctx context.Context, id, workspaceID string) (domainmap.Snapshot, error) {
	const q = `
SELECT id, workspace_id, entity_count, relation_count, count_only, created_at
FROM dm_snapshots
WHERE id = $1 AND workspace_id = $2`

	var s domainmap.Snapshot
	err := r.pool.QueryRow(ctx, q, id, workspaceID).Scan(
		&s.ID, &s.WorkspaceID, &s.EntityCount, &s.RelationCount, &s.CountOnly, &s.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainmap.Snapshot{}, domainmap.ErrNotFound
	}
	if err != nil {
		return domainmap.Snapshot{}, fmt.Errorf("snapshot repo: get id=%q: %w", id, err)
	}
	return s, nil
}

// List returns all snapshots for the given workspace ordered by CreatedAt
// descending (newest first).
// Returns an empty (non-nil) slice when the workspace has no snapshots.
func (r *PgSnapshotRepo) List(ctx context.Context, workspaceID string) ([]domainmap.Snapshot, error) {
	const q = `
SELECT id, workspace_id, entity_count, relation_count, count_only, created_at
FROM dm_snapshots
WHERE workspace_id = $1
ORDER BY created_at DESC`

	rows, err := r.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("snapshot repo: list: %w", err)
	}
	defer rows.Close()

	out := make([]domainmap.Snapshot, 0)
	for rows.Next() {
		var s domainmap.Snapshot
		if err := rows.Scan(
			&s.ID, &s.WorkspaceID, &s.EntityCount, &s.RelationCount, &s.CountOnly, &s.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("snapshot repo: list scan: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("snapshot repo: list rows: %w", err)
	}
	return out, nil
}

// Save inserts or replaces the snapshot. CreatedAt is persisted exactly as
// supplied — the repo never generates a timestamp.
//
// Returns domainmap.ErrSnapshotTooLarge when CountOnly is false and either
// EntityCount or RelationCount exceeds the configured size limit.
func (r *PgSnapshotRepo) Save(ctx context.Context, s domainmap.Snapshot) error {
	if !s.CountOnly && (s.EntityCount > r.sizeLimit || s.RelationCount > r.sizeLimit) {
		return domainmap.ErrSnapshotTooLarge
	}

	const q = `
INSERT INTO dm_snapshots (id, workspace_id, entity_count, relation_count, count_only, created_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (id) DO UPDATE
    SET workspace_id   = EXCLUDED.workspace_id,
        entity_count   = EXCLUDED.entity_count,
        relation_count = EXCLUDED.relation_count,
        count_only     = EXCLUDED.count_only,
        created_at     = EXCLUDED.created_at`

	if _, err := r.pool.Exec(ctx, q,
		s.ID, s.WorkspaceID, s.EntityCount, s.RelationCount, s.CountOnly, s.CreatedAt,
	); err != nil {
		return fmt.Errorf("snapshot repo: save id=%q: %w", s.ID, err)
	}
	return nil
}

// Delete removes the snapshot identified by (id, workspaceID).
// It is not an error to delete a non-existent snapshot.
func (r *PgSnapshotRepo) Delete(ctx context.Context, id, workspaceID string) error {
	const q = `DELETE FROM dm_snapshots WHERE id = $1 AND workspace_id = $2`
	if _, err := r.pool.Exec(ctx, q, id, workspaceID); err != nil {
		return fmt.Errorf("snapshot repo: delete id=%q: %w", id, err)
	}
	return nil
}
