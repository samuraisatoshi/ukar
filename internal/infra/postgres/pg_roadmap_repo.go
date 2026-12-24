package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/roadmap"
)

// ErrRoadmapNotFound is an alias to the canonical domain sentinel.
// Deprecated: use roadmap.ErrNotFound directly.
var ErrRoadmapNotFound = roadmap.ErrNotFound

// ── PgReleaseRepo ─────────────────────────────────────────────────────────────

// Compile-time assertion.
var _ roadmap.ReleaseRepository = (*PgReleaseRepo)(nil)

// PgReleaseRepo implements ReleaseRepository against Postgres.
type PgReleaseRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgReleaseRepo returns a release repo bound to workspaceID (CD-742: releases
// are workspace-scoped since releases PK is composite (id, workspace_id)).
func NewPgReleaseRepo(pool *pgxpool.Pool, workspaceID string) *PgReleaseRepo {
	return &PgReleaseRepo{pool: pool, workspaceID: workspaceID}
}

// Save upserts a release.
func (r *PgReleaseRepo) Save(ctx context.Context, rel roadmap.Release) error {
	itemsJSON, err := json.Marshal(rel.RoadmapItemIDs)
	if err != nil {
		return fmt.Errorf("pg_roadmap_repo.Release.Save: marshal item ids: %w", err)
	}
	const q = `
INSERT INTO releases (id, workspace_id, title, description, version, status, roadmap_item_ids, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
ON CONFLICT (id, workspace_id) DO UPDATE SET
    title=EXCLUDED.title, description=EXCLUDED.description, version=EXCLUDED.version,
    status=EXCLUDED.status, roadmap_item_ids=EXCLUDED.roadmap_item_ids, updated_at=EXCLUDED.updated_at`
	if _, err := r.pool.Exec(ctx, q,
		rel.ID, rel.WorkspaceID, rel.Title, nullStr(rel.Description),
		rel.Version, string(rel.Status), itemsJSON, rel.CreatedAt, rel.UpdatedAt,
	); err != nil {
		return fmt.Errorf("pg_roadmap_repo.Release.Save: %w", err)
	}
	return nil
}

// FindByID returns a release by its ID or ErrRoadmapNotFound.
func (r *PgReleaseRepo) FindByID(ctx context.Context, id string) (roadmap.Release, error) {
	const q = `SELECT id, workspace_id, title, COALESCE(description,''), version, status, roadmap_item_ids, created_at, updated_at
	           FROM releases WHERE id=$1 AND workspace_id=$2`
	rel, err := r.scanRelease(r.pool.QueryRow(ctx, q, id, r.workspaceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return roadmap.Release{}, ErrRoadmapNotFound
	}
	if err != nil {
		return roadmap.Release{}, fmt.Errorf("pg_roadmap_repo.Release.FindByID: %w", err)
	}
	return rel, nil
}

// List returns all releases for a workspace ordered by created_at.
func (r *PgReleaseRepo) List(ctx context.Context, workspaceID string) ([]roadmap.Release, error) {
	const q = `SELECT id, workspace_id, title, COALESCE(description,''), version, status, roadmap_item_ids, created_at, updated_at
	           FROM releases WHERE workspace_id=$1 ORDER BY created_at`
	rows, err := r.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_roadmap_repo.Release.List: %w", err)
	}
	defer rows.Close()
	var out []roadmap.Release
	for rows.Next() {
		rel, err := r.scanRelease(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_roadmap_repo.Release.List scan: %w", err)
		}
		out = append(out, rel)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pg_roadmap_repo.Release.List rows: %w", err)
	}
	if out == nil {
		out = []roadmap.Release{}
	}
	return out, nil
}

// Delete removes a release by ID.
func (r *PgReleaseRepo) Delete(ctx context.Context, id string) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM releases WHERE id=$1 AND workspace_id=$2`, id, r.workspaceID); err != nil {
		return fmt.Errorf("pg_roadmap_repo.Release.Delete: %w", err)
	}
	return nil
}

func (r *PgReleaseRepo) scanRelease(row rowScanner) (roadmap.Release, error) {
	var (
		rel      roadmap.Release
		statusS  string
		itemsRaw []byte
	)
	if err := row.Scan(
		&rel.ID, &rel.WorkspaceID, &rel.Title, &rel.Description,
		&rel.Version, &statusS, &itemsRaw, &rel.CreatedAt, &rel.UpdatedAt,
	); err != nil {
		return roadmap.Release{}, err
	}
	rel.Status = roadmap.ReleaseStatus(statusS)
	if err := json.Unmarshal(itemsRaw, &rel.RoadmapItemIDs); err != nil {
		rel.RoadmapItemIDs = []string{}
	}
	if rel.RoadmapItemIDs == nil {
		rel.RoadmapItemIDs = []string{}
	}
	return rel, nil
}

// ── PgRoadmapItemRepo ─────────────────────────────────────────────────────────

// Compile-time assertion.
var _ roadmap.RoadmapItemRepository = (*PgRoadmapItemRepo)(nil)

// PgRoadmapItemRepo implements RoadmapItemRepository against Postgres.
type PgRoadmapItemRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgRoadmapItemRepo returns an item repo bound to workspaceID (CD-742: items
// are workspace-scoped since roadmap_items PK is composite (id, workspace_id)).
func NewPgRoadmapItemRepo(pool *pgxpool.Pool, workspaceID string) *PgRoadmapItemRepo {
	return &PgRoadmapItemRepo{pool: pool, workspaceID: workspaceID}
}

// Save upserts a roadmap item.
func (r *PgRoadmapItemRepo) Save(ctx context.Context, item roadmap.RoadmapItem) error {
	epicJSON, err := json.Marshal(item.EpicIDs)
	if err != nil {
		return fmt.Errorf("pg_roadmap_repo.Item.Save: marshal epic ids: %w", err)
	}
	const q = `
INSERT INTO roadmap_items (id, workspace_id, release_id, title, description, epic_ids, status, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
ON CONFLICT (id, workspace_id) DO UPDATE SET
    title=EXCLUDED.title, description=EXCLUDED.description, release_id=EXCLUDED.release_id,
    epic_ids=EXCLUDED.epic_ids, status=EXCLUDED.status, updated_at=EXCLUDED.updated_at`
	if _, err := r.pool.Exec(ctx, q,
		item.ID, item.WorkspaceID, item.ReleaseID, item.Title, nullStr(item.Description),
		epicJSON, string(item.Status), item.CreatedAt, item.UpdatedAt,
	); err != nil {
		return fmt.Errorf("pg_roadmap_repo.Item.Save: %w", err)
	}
	return nil
}

// FindByID returns an item by its ID or ErrRoadmapNotFound.
func (r *PgRoadmapItemRepo) FindByID(ctx context.Context, id string) (roadmap.RoadmapItem, error) {
	const q = `SELECT id, workspace_id, release_id, title, COALESCE(description,''), epic_ids, status, created_at, updated_at
	           FROM roadmap_items WHERE id=$1 AND workspace_id=$2`
	item, err := r.scanItem(r.pool.QueryRow(ctx, q, id, r.workspaceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return roadmap.RoadmapItem{}, ErrRoadmapNotFound
	}
	if err != nil {
		return roadmap.RoadmapItem{}, fmt.Errorf("pg_roadmap_repo.Item.FindByID: %w", err)
	}
	return item, nil
}

// ListByRelease returns all items for a release ordered by created_at.
func (r *PgRoadmapItemRepo) ListByRelease(ctx context.Context, releaseID string) ([]roadmap.RoadmapItem, error) {
	const q = `SELECT id, workspace_id, release_id, title, COALESCE(description,''), epic_ids, status, created_at, updated_at
	           FROM roadmap_items WHERE release_id=$1 AND workspace_id=$2 ORDER BY created_at`
	rows, err := r.pool.Query(ctx, q, releaseID, r.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_roadmap_repo.Item.ListByRelease: %w", err)
	}
	defer rows.Close()
	var out []roadmap.RoadmapItem
	for rows.Next() {
		item, err := r.scanItem(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_roadmap_repo.Item.ListByRelease scan: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pg_roadmap_repo.Item.ListByRelease rows: %w", err)
	}
	if out == nil {
		out = []roadmap.RoadmapItem{}
	}
	return out, nil
}

// Delete removes an item by ID.
func (r *PgRoadmapItemRepo) Delete(ctx context.Context, id string) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM roadmap_items WHERE id=$1 AND workspace_id=$2`, id, r.workspaceID); err != nil {
		return fmt.Errorf("pg_roadmap_repo.Item.Delete: %w", err)
	}
	return nil
}

func (r *PgRoadmapItemRepo) scanItem(row rowScanner) (roadmap.RoadmapItem, error) {
	var (
		item     roadmap.RoadmapItem
		statusS  string
		epicRaw  []byte
	)
	if err := row.Scan(
		&item.ID, &item.WorkspaceID, &item.ReleaseID, &item.Title, &item.Description,
		&epicRaw, &statusS, &item.CreatedAt, &item.UpdatedAt,
	); err != nil {
		return roadmap.RoadmapItem{}, err
	}
	item.Status = roadmap.ItemStatus(statusS)
	if err := json.Unmarshal(epicRaw, &item.EpicIDs); err != nil {
		item.EpicIDs = []string{}
	}
	if item.EpicIDs == nil {
		item.EpicIDs = []string{}
	}
	return item, nil
}
