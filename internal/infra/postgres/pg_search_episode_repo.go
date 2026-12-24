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
	_ memory.SearchEpisodeWriter = (*PgSearchEpisodeRepo)(nil)
	_ memory.SearchEpisodeReader = (*PgSearchEpisodeRepo)(nil)
)

// PgSearchEpisodeRepo persists RAG search episodes per workspace/session/card.
type PgSearchEpisodeRepo struct {
	pool *pgxpool.Pool
}

// NewPgSearchEpisodeRepo returns a repo backed by pool.
func NewPgSearchEpisodeRepo(pool *pgxpool.Pool) *PgSearchEpisodeRepo {
	return &PgSearchEpisodeRepo{pool: pool}
}

// Save inserts a new search episode; sets ID if empty.
func (r *PgSearchEpisodeRepo) Save(ctx context.Context, e *memory.SearchEpisode) error {
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	if e.ResultsJSON == nil {
		e.ResultsJSON = []byte("[]")
	}
	const q = `
INSERT INTO rag_search_episodes
  (id, workspace_id, session_id, card_id, agent_name, namespace, query,
   hit_count, top_score, results_json, created_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`
	_, err := r.pool.Exec(ctx, q,
		e.ID, e.WorkspaceID, nilIfEmpty(e.SessionID), nilIfEmpty(e.CardID),
		nilIfEmpty(e.AgentName), e.Namespace, e.Query,
		e.HitCount, e.TopScore, e.ResultsJSON, e.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("pg_search_episode_repo: save ws=%q: %w", e.WorkspaceID, err)
	}
	return nil
}

// ListByQuery returns recent episodes matching workspace and query substring.
func (r *PgSearchEpisodeRepo) ListByQuery(ctx context.Context, workspaceID, query string, limit int) ([]*memory.SearchEpisode, error) {
	const q = `
SELECT id, workspace_id, COALESCE(session_id,''), COALESCE(card_id,''),
       COALESCE(agent_name,''), namespace, query, hit_count, top_score, results_json, created_at
FROM rag_search_episodes
WHERE workspace_id = $1 AND query ILIKE $2
ORDER BY created_at DESC
LIMIT $3`
	rows, err := r.pool.Query(ctx, q, workspaceID, "%"+query+"%", limit)
	if err != nil {
		return nil, fmt.Errorf("pg_search_episode_repo: list ws=%q: %w", workspaceID, err)
	}
	defer rows.Close()

	var out []*memory.SearchEpisode
	for rows.Next() {
		e := &memory.SearchEpisode{}
		if err := rows.Scan(
			&e.ID, &e.WorkspaceID, &e.SessionID, &e.CardID,
			&e.AgentName, &e.Namespace, &e.Query,
			&e.HitCount, &e.TopScore, &e.ResultsJSON, &e.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("pg_search_episode_repo: scan: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

