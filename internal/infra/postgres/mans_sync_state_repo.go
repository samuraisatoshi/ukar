package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PgMansSyncStateRepo persists MANS episode and antigen correlation fail-open in Postgres.
type PgMansSyncStateRepo struct {
	pool *pgxpool.Pool
}

// NewPgMansSyncStateRepo constructs a PgMansSyncStateRepo; nil pool disables persistence cleanly.
func NewPgMansSyncStateRepo(pool *pgxpool.Pool) *PgMansSyncStateRepo {
	if pool == nil {
		return nil
	}
	return &PgMansSyncStateRepo{pool: pool}
}

// SaveEpisode upserts the latest MANS episode ID for (workspace, scopeKey).
func (r *PgMansSyncStateRepo) SaveEpisode(ctx context.Context, workspaceID, scopeKey, topic string, episodeID int64) error {
	if r == nil || r.pool == nil || episodeID < 1 {
		return nil
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO mans_sync_episodes (workspace_id, scope_key, topic, episode_id, updated_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (workspace_id, scope_key)
		DO UPDATE SET topic = EXCLUDED.topic, episode_id = EXCLUDED.episode_id, updated_at = now()
	`, workspaceID, scopeKey, topic, episodeID)
	return err
}

// LatestEpisode returns the stored episode ID for (workspace, scopeKey), or 0 when absent.
func (r *PgMansSyncStateRepo) LatestEpisode(ctx context.Context, workspaceID, scopeKey string) (int64, error) {
	if r == nil || r.pool == nil {
		return 0, nil
	}
	var id int64
	err := r.pool.QueryRow(ctx, `
		SELECT episode_id FROM mans_sync_episodes
		WHERE workspace_id = $1 AND scope_key = $2
	`, workspaceID, scopeKey).Scan(&id)
	if err == pgx.ErrNoRows {
		return 0, nil
	}
	return id, err
}

// RecordAntigen persists an unresolved antigen correlation for (workspace, cardID).
func (r *PgMansSyncStateRepo) RecordAntigen(ctx context.Context, workspaceID, cardID, topic, antigenID string) error {
	if r == nil || r.pool == nil || antigenID == "" {
		return nil
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO mans_sync_antigens (workspace_id, card_id, topic, antigen_id, resolved, created_at)
		VALUES ($1, $2, $3, $4, FALSE, now())
		ON CONFLICT (workspace_id, card_id, antigen_id) DO NOTHING
	`, workspaceID, cardID, topic, antigenID)
	return err
}

// ListOpenAntigens returns unresolved antigen IDs tracked for (workspace, cardID).
func (r *PgMansSyncStateRepo) ListOpenAntigens(ctx context.Context, workspaceID, cardID string) ([]string, error) {
	if r == nil || r.pool == nil {
		return nil, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT antigen_id FROM mans_sync_antigens
		WHERE workspace_id = $1 AND card_id = $2 AND NOT resolved
		ORDER BY created_at ASC
	`, workspaceID, cardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr == nil && id != "" {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

// MarkAntigenResolved marks an antigen resolved in durable correlation storage.
func (r *PgMansSyncStateRepo) MarkAntigenResolved(ctx context.Context, workspaceID, cardID, antigenID string) error {
	if r == nil || r.pool == nil || antigenID == "" {
		return nil
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE mans_sync_antigens
		SET resolved = TRUE, resolved_at = now()
		WHERE workspace_id = $1 AND card_id = $2 AND antigen_id = $3
	`, workspaceID, cardID, antigenID)
	return err
}
