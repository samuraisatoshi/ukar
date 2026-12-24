package postgres

import (
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"context"

	"github.com/jackc/pgx/v5"
)

// ─── Edge ─────────────────────────────────────────────────────────────────────
// CD-ICG-WORKSPACE-ID-MANDATORY: edges are keyed by (workspace_id, id) and
// FK-constrained to (workspace_id, from_id)/(workspace_id, to_id) against
// icg_entities — an edge can only ever link two entities of the same
// workspace, enforced at the database level, not just by convention.

func (s *PgICGStore) UpsertEdge(ctx context.Context, e icg.Edge) error {
	meta := jsonOrNull(e.Metadata)
	_, err := s.q.Exec(ctx, `
		INSERT INTO icg_edges (id, from_id, to_id, relation_type, metadata, workspace_id)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (workspace_id, from_id, to_id, relation_type) DO UPDATE SET
			metadata = EXCLUDED.metadata
	`, e.ID, e.FromID, e.ToID, e.RelationType, []byte(meta), e.WorkspaceID)
	if err != nil && icgDuplicate(err) {
		return icg.ErrDuplicateEdge
	}
	return err
}

func (s *PgICGStore) listEdges(ctx context.Context, workspaceID, col, val string) ([]icg.Edge, error) {
	rows, err := s.q.Query(ctx,
		`SELECT id, from_id, to_id, relation_type, metadata, workspace_id, created_at FROM icg_edges WHERE workspace_id = $1 AND `+col+` = $2`,
		workspaceID, val)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanEdges(rows)
}

func (s *PgICGStore) ListEdgesFrom(ctx context.Context, workspaceID, entityID string) ([]icg.Edge, error) {
	return s.listEdges(ctx, workspaceID, "from_id", entityID)
}

func (s *PgICGStore) ListEdgesTo(ctx context.Context, workspaceID, entityID string) ([]icg.Edge, error) {
	return s.listEdges(ctx, workspaceID, "to_id", entityID)
}

func (s *PgICGStore) ListEdgesByEnv(ctx context.Context, workspaceID, env string) ([]icg.Edge, error) {
	rows, err := s.q.Query(ctx, `
		SELECT e.id, e.from_id, e.to_id, e.relation_type, e.metadata, e.workspace_id, e.created_at
		FROM icg_edges e
		JOIN icg_entities ent ON ent.workspace_id = e.workspace_id AND ent.id = e.from_id
		WHERE e.workspace_id = $1 AND ent.env = $2 ORDER BY e.created_at
	`, workspaceID, env)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanEdges(rows)
}

func scanEdges(rows pgx.Rows) ([]icg.Edge, error) {
	var out []icg.Edge
	for rows.Next() {
		var e icg.Edge
		var meta []byte
		if err := rows.Scan(&e.ID, &e.FromID, &e.ToID, &e.RelationType, &meta, &e.WorkspaceID, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Metadata = meta
		out = append(out, e)
	}
	return out, rows.Err()
}
