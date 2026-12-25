package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PgOntologyMineHashStore persists ontology.mine module content hashes so
// unchanged modules skip LLM calls across ukar-core restarts (ADR-018).
type PgOntologyMineHashStore struct {
	pool *pgxpool.Pool
}

// NewPgOntologyMineHashStore builds a Postgres-backed module hash store.
func NewPgOntologyMineHashStore(pool *pgxpool.Pool) *PgOntologyMineHashStore {
	return &PgOntologyMineHashStore{pool: pool}
}

// GetModuleHash returns the stored SHA-256 content hash for (workspaceID, moduleName).
func (s *PgOntologyMineHashStore) GetModuleHash(ctx context.Context, workspaceID, moduleName string) string {
	if s == nil || s.pool == nil || workspaceID == "" || moduleName == "" {
		return ""
	}
	var hash string
	err := s.pool.QueryRow(ctx, `
		SELECT content_hash
		FROM onto_module_mine_hashes
		WHERE workspace_id = $1 AND module_name = $2`,
		workspaceID, moduleName,
	).Scan(&hash)
	if err != nil {
		return ""
	}
	return hash
}

// SetModuleHash upserts the SHA-256 content hash for (workspaceID, moduleName).
func (s *PgOntologyMineHashStore) SetModuleHash(ctx context.Context, workspaceID, moduleName, hash string) {
	if s == nil || s.pool == nil || workspaceID == "" || moduleName == "" || hash == "" {
		return
	}
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO onto_module_mine_hashes (workspace_id, module_name, content_hash, updated_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (workspace_id, module_name)
		DO UPDATE SET content_hash = EXCLUDED.content_hash, updated_at = now()`,
		workspaceID, moduleName, hash,
	)
}
