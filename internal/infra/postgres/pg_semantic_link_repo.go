package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/memory"
)

var (
	_ memory.SemanticLinkWriter = (*PgSemanticLinkRepo)(nil)
	_ memory.SemanticLinkReader = (*PgSemanticLinkRepo)(nil)
)

// PgSemanticLinkRepo persists typed cross-domain semantic links with Hebbian weights.
type PgSemanticLinkRepo struct {
	pool *pgxpool.Pool
}

// NewPgSemanticLinkRepo returns a repo backed by pool.
func NewPgSemanticLinkRepo(pool *pgxpool.Pool) *PgSemanticLinkRepo {
	return &PgSemanticLinkRepo{pool: pool}
}

// Save upserts a semantic link; duplicate (workspace+src+tgt+kind) is silently ignored.
func (r *PgSemanticLinkRepo) Save(ctx context.Context, l *memory.SemanticLink) error {
	if l.ID == "" {
		l.ID = uuid.NewString()
	}
	if l.Weight == 0 {
		l.Weight = 1.0
	}
	if l.CreatedAt.IsZero() {
		l.CreatedAt = time.Now().UTC()
	}
	const q = `
INSERT INTO semantic_links
  (id, workspace_id, source_type, source_id, target_type, target_id,
   kind, weight, activation_count, created_by, created_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
ON CONFLICT (workspace_id, source_type, source_id, target_type, target_id, kind) DO NOTHING`
	_, err := r.pool.Exec(ctx, q,
		l.ID, l.WorkspaceID, l.SourceType, l.SourceID, l.TargetType, l.TargetID,
		l.Kind, l.Weight, l.ActivationCount, nilIfEmpty(l.CreatedBy), l.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("pg_semantic_link_repo: save ws=%q: %w", l.WorkspaceID, err)
	}
	return nil
}

// UpdateWeight increments weight by delta for the given link ID.
func (r *PgSemanticLinkRepo) UpdateWeight(ctx context.Context, id string, delta float64) error {
	const q = `UPDATE semantic_links SET weight = weight + $1, activation_count = activation_count + 1 WHERE id = $2`
	tag, err := r.pool.Exec(ctx, q, delta, id)
	if err != nil {
		return fmt.Errorf("pg_semantic_link_repo: update-weight id=%q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("pg_semantic_link_repo: update-weight id=%q: not found", id)
	}
	return nil
}

// ListBySource returns links whose source matches workspace+type+id.
func (r *PgSemanticLinkRepo) ListBySource(ctx context.Context, workspaceID, sourceType, sourceID string) ([]*memory.SemanticLink, error) {
	const q = `
SELECT id, workspace_id, source_type, source_id, target_type, target_id,
       kind, weight, activation_count, COALESCE(created_by,''), created_at
FROM semantic_links
WHERE workspace_id=$1 AND source_type=$2 AND source_id=$3
ORDER BY weight DESC`
	return r.queryLinks(ctx, q, workspaceID, sourceType, sourceID)
}

// ListByTarget returns links whose target matches workspace+type+id.
func (r *PgSemanticLinkRepo) ListByTarget(ctx context.Context, workspaceID, targetType, targetID string) ([]*memory.SemanticLink, error) {
	const q = `
SELECT id, workspace_id, source_type, source_id, target_type, target_id,
       kind, weight, activation_count, COALESCE(created_by,''), created_at
FROM semantic_links
WHERE workspace_id=$1 AND target_type=$2 AND target_id=$3
ORDER BY weight DESC`
	return r.queryLinks(ctx, q, workspaceID, targetType, targetID)
}

func (r *PgSemanticLinkRepo) queryLinks(ctx context.Context, q, workspaceID, typ, id string) ([]*memory.SemanticLink, error) {
	rows, err := r.pool.Query(ctx, q, workspaceID, typ, id)
	if err != nil {
		return nil, fmt.Errorf("pg_semantic_link_repo: query: %w", err)
	}
	defer rows.Close()

	var out []*memory.SemanticLink
	for rows.Next() {
		l := &memory.SemanticLink{}
		if err := rows.Scan(
			&l.ID, &l.WorkspaceID, &l.SourceType, &l.SourceID, &l.TargetType, &l.TargetID,
			&l.Kind, &l.Weight, &l.ActivationCount, &l.CreatedBy, &l.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("pg_semantic_link_repo: scan: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
