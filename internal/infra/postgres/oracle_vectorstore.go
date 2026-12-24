package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// compile-time assertion: PgOracleStore must implement vector.OracleStore.
var _ vector.OracleStore = (*PgOracleStore)(nil)

// PgOracleStore is a pgvector-backed implementation of vector.OracleStore.
// It operates on the oracle_embeddings table which has no workspace_id column —
// oracle data is globally shared across all workspaces.
type PgOracleStore struct {
	pool *pgxpool.Pool
}

// NewOracleStore returns a PgOracleStore backed by the provided pool.
func NewOracleStore(pool *pgxpool.Pool) *PgOracleStore {
	return &PgOracleStore{pool: pool}
}

// UpsertOracle inserts or replaces oracle embeddings keyed by ID.
func (s *PgOracleStore) UpsertOracle(ctx context.Context, items ...vector.Embedding) error {
	for i, item := range items {
		if len(item.Vector) == 0 {
			return fmt.Errorf("oracle_vectorstore: item[%d] id=%q has empty vector", i, item.ID)
		}
		if len(item.Vector) != vector.Dimensions {
			return fmt.Errorf("oracle_vectorstore: item[%d] id=%q: %w: got %d, want %d",
				i, item.ID, vector.ErrDimensionMismatch, len(item.Vector), vector.Dimensions)
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("oracle_vectorstore: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const query = `
INSERT INTO oracle_embeddings (id, namespace, embedding, metadata)
VALUES ($1, $2, $3::vector, $4)
ON CONFLICT (id) DO UPDATE
    SET namespace  = EXCLUDED.namespace,
        embedding  = EXCLUDED.embedding,
        metadata   = EXCLUDED.metadata,
        created_at = now()`

	for _, item := range items {
		meta, err := marshalMetadata(item.Metadata)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, query, item.ID, item.Namespace, encodePgVector(item.Vector), meta); err != nil {
			return fmt.Errorf("oracle_vectorstore: upsert id=%q: %w", item.ID, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("oracle_vectorstore: commit: %w", err)
	}
	return nil
}

// oracleIVFFlatLists must match the ivfflat index's WITH (lists=...) value
// (oracle_embeddings_embedding_idx). Postgres defaults ivfflat.probes to 1 —
// only 1 of the index's lists is searched per query, which gives poor recall
// (CD-ORACLE-REINDEX-STALE: a genuinely top-1-by-exact-distance chunk didn't
// surface in the top 5 approximate results). The corpus is small enough
// (~1.5k rows) that probing every list costs nothing and is recall-equivalent
// to an exact scan.
const oracleIVFFlatLists = 32

// SearchOracle returns the top-k oracle embeddings most similar to query using cosine similarity.
func (s *PgOracleStore) SearchOracle(ctx context.Context, query []float32, k int) ([]vector.Match, error) {
	if len(query) == 0 {
		return nil, vector.ErrEmptyQuery
	}
	if k <= 0 {
		return nil, vector.ErrInvalidK
	}
	if len(query) != vector.Dimensions {
		return nil, fmt.Errorf("oracle_vectorstore: search: %w: got %d, want %d",
			vector.ErrDimensionMismatch, len(query), vector.Dimensions)
	}

	const sqlQ = `
SELECT id, metadata, 1 - (embedding <=> $1::vector) AS score
FROM oracle_embeddings
ORDER BY embedding <=> $1::vector
LIMIT $2`

	// ivfflat.probes is a session (SET) setting, not a bind parameter — scope
	// it to a dedicated connection so it never leaks onto an unrelated query
	// that later reuses the same pooled connection.
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("oracle_vectorstore: acquire connection: %w", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, fmt.Sprintf("SET ivfflat.probes = %d", oracleIVFFlatLists)); err != nil {
		return nil, fmt.Errorf("oracle_vectorstore: set ivfflat.probes: %w", err)
	}

	rows, err := conn.Query(ctx, sqlQ, encodePgVector(query), k)
	if err != nil {
		return nil, fmt.Errorf("oracle_vectorstore: search query: %w", err)
	}
	defer rows.Close()

	var matches []vector.Match
	for rows.Next() {
		var (
			id       string
			metaJSON []byte
			score    float32
		)
		if err := rows.Scan(&id, &metaJSON, &score); err != nil {
			return nil, fmt.Errorf("oracle_vectorstore: scan row: %w", err)
		}
		var meta map[string]string
		if err := json.Unmarshal(metaJSON, &meta); err != nil {
			return nil, fmt.Errorf("oracle_vectorstore: unmarshal metadata id=%q: %w", id, err)
		}
		matches = append(matches, vector.Match{ID: id, Score: score, Metadata: meta})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("oracle_vectorstore: rows error: %w", err)
	}
	return matches, nil
}

// ListOracleGuides returns the most-recent indexed_at timestamp per source_guide
// present in the oracle_embeddings table. Guides with no source_guide metadata
// are excluded. Used by oracle.health (CD-1064) to detect parity issues.
func (s *PgOracleStore) ListOracleGuides(ctx context.Context) (map[string]time.Time, error) {
	const q = `
SELECT metadata->>'source_guide' AS sg, MAX(created_at) AS indexed_at
FROM oracle_embeddings
WHERE metadata->>'source_guide' IS NOT NULL
  AND metadata->>'source_guide' != ''
GROUP BY metadata->>'source_guide'`

	rows, err := s.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("oracle_vectorstore: list guides: %w", err)
	}
	defer rows.Close()

	result := make(map[string]time.Time)
	for rows.Next() {
		var sg string
		var indexedAt time.Time
		if err := rows.Scan(&sg, &indexedAt); err != nil {
			return nil, fmt.Errorf("oracle_vectorstore: scan guide row: %w", err)
		}
		result[sg] = indexedAt
	}
	return result, rows.Err()
}

// DeleteOracleBySourceGuide removes all oracle embeddings whose metadata
// source_guide value matches any of the provided names. Returns deleted count.
// Used by oracle.reindex (CD-1066) to prune orphan chunks.
func (s *PgOracleStore) DeleteOracleBySourceGuide(ctx context.Context, sourceGuides ...string) (int, error) {
	if len(sourceGuides) == 0 {
		return 0, nil
	}
	placeholders := make([]string, len(sourceGuides))
	args := make([]any, len(sourceGuides))
	for i, sg := range sourceGuides {
		placeholders[i] = "$" + strconv.Itoa(i+1)
		args[i] = sg
	}
	q := "DELETE FROM oracle_embeddings WHERE metadata->>'source_guide' IN (" + strings.Join(placeholders, ",") + ")"
	cmd, err := s.pool.Exec(ctx, q, args...)
	if err != nil {
		return 0, fmt.Errorf("oracle_vectorstore: delete by source_guide: %w", err)
	}
	return int(cmd.RowsAffected()), nil
}

// DeleteOracle removes oracle embeddings by ID. No-op when ids is empty.
func (s *PgOracleStore) DeleteOracle(ctx context.Context, ids ...string) error {
	if len(ids) == 0 {
		return nil
	}
	args := make([]any, len(ids))
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		args[i] = id
		placeholders[i] = "$" + strconv.Itoa(i+1)
	}
	q := "DELETE FROM oracle_embeddings WHERE id IN (" + strings.Join(placeholders, ",") + ")"
	if _, err := s.pool.Exec(ctx, q, args...); err != nil {
		return fmt.Errorf("oracle_vectorstore: delete: %w", err)
	}
	return nil
}
