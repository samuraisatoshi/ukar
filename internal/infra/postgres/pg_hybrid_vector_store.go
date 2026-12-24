package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

var _ vector.HybridSearcher = (*PgVectorStore)(nil)

// SearchHybrid fuses cosine similarity, full-text rank, and exact/trigram symbol
// matching in SQL using Reciprocal Rank Fusion (k=60). All tenant and metadata
// filters run inside the materialized scoped CTE BEFORE ranking and LIMIT.
func (s *PgVectorStore) SearchHybrid(ctx context.Context, q vector.HybridQuery) ([]vector.HybridMatch, error) {
	ws := strings.TrimSpace(q.WorkspaceID)
	if ws == "" {
		return nil, vector.ErrEmptyWorkspace
	}
	if q.K <= 0 {
		return nil, vector.ErrInvalidK
	}
	hasVec := len(q.QueryVector) > 0
	if hasVec && len(q.QueryVector) != vector.Dimensions {
		return nil, fmt.Errorf("vectorstore: hybrid search: %w: got %d, want %d",
			vector.ErrDimensionMismatch, len(q.QueryVector), vector.Dimensions)
	}
	queryText := strings.TrimSpace(q.QueryText)
	if !hasVec && queryText == "" {
		return nil, vector.ErrEmptyQuery
	}

	pool := max(q.K*5, 50)
	args := []any{ws}
	addArg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	var where []string
	where = append(where, "workspace_id = $1")
	if ns := strings.TrimSpace(q.Namespace); ns != "" {
		where = append(where, "namespace = "+addArg(ns))
	}
	if src := strings.TrimSpace(q.Source); src != "" {
		where = append(where, "metadata->>'source' = "+addArg(src))
	}
	if len(q.MetadataFilter) > 0 {
		b, err := json.Marshal(q.MetadataFilter)
		if err != nil {
			return nil, fmt.Errorf("vectorstore: hybrid filter marshal: %w", err)
		}
		where = append(where, "metadata @> "+addArg(string(b))+"::jsonb")
	}

	poolArg := addArg(pool)
	kArg := addArg(q.K)

	var ctes []string
	ctes = append(ctes, fmt.Sprintf(`scoped AS MATERIALIZED (
  SELECT id, metadata, embedding, search_text, search_tsv
  FROM embeddings
  WHERE %s
)`, strings.Join(where, " AND ")))

	if hasVec {
		vecArg := addArg(encodePgVector(q.QueryVector))
		ctes = append(ctes, fmt.Sprintf(`vec_ranks AS (
  SELECT id, ROW_NUMBER() OVER (ORDER BY embedding <=> %s::vector ASC, id ASC) AS rn
  FROM scoped
  ORDER BY embedding <=> %s::vector ASC, id ASC
  LIMIT %s
)`, vecArg, vecArg, poolArg))
	} else {
		ctes = append(ctes, `vec_ranks AS (SELECT NULL::text AS id, NULL::bigint AS rn WHERE false)`)
	}

	if queryText != "" {
		txtArg := addArg(queryText)
		ctes = append(ctes, fmt.Sprintf(`fts_ranks AS (
  SELECT id, ROW_NUMBER() OVER (ORDER BY ts_rank_cd(search_tsv, plainto_tsquery('pg_catalog.simple', %s)) DESC, id ASC) AS rn
  FROM scoped
  WHERE search_tsv @@ plainto_tsquery('pg_catalog.simple', %s)
  ORDER BY ts_rank_cd(search_tsv, plainto_tsquery('pg_catalog.simple', %s)) DESC, id ASC
  LIMIT %s
)`, txtArg, txtArg, txtArg, poolArg))
		ctes = append(ctes, fmt.Sprintf(`trgm_ranks AS (
  SELECT id, ROW_NUMBER() OVER (
    ORDER BY
      CASE WHEN id = %s OR metadata->>'fqn' = %s OR metadata->>'entity_fqn' = %s THEN 0 ELSE 1 END ASC,
      similarity(search_text, %s) DESC,
      id ASC
  ) AS rn
  FROM scoped
  WHERE id = %s
     OR metadata->>'fqn' = %s
     OR metadata->>'entity_fqn' = %s
     OR strpos(lower(search_text), lower(%s)) > 0
     OR search_text %% %s
  LIMIT %s
)`, txtArg, txtArg, txtArg, txtArg, txtArg, txtArg, txtArg, txtArg, txtArg, poolArg))
	} else {
		ctes = append(ctes, `fts_ranks AS (SELECT NULL::text AS id, NULL::bigint AS rn WHERE false)`)
		ctes = append(ctes, `trgm_ranks AS (SELECT NULL::text AS id, NULL::bigint AS rn WHERE false)`)
	}

	sql := fmt.Sprintf(`WITH %s,
fused AS (
  SELECT
    COALESCE(v.id, f.id, t.id) AS id,
    COALESCE(v.rn, 0)::int AS v_rank,
    COALESCE(f.rn, 0)::int AS f_rank,
    COALESCE(t.rn, 0)::int AS t_rank,
    (COALESCE(1.0 / (%d + v.rn), 0.0) +
     COALESCE(1.0 / (%d + f.rn), 0.0) +
     COALESCE(1.0 / (%d + t.rn), 0.0))::float4 AS rrf_score
  FROM vec_ranks v
  FULL OUTER JOIN fts_ranks f ON f.id = v.id
  FULL OUTER JOIN trgm_ranks t ON t.id = COALESCE(v.id, f.id)
)
SELECT s.id, s.metadata, f.rrf_score, f.v_rank, f.f_rank, f.t_rank
FROM fused f
JOIN scoped s ON s.id = f.id
ORDER BY f.rrf_score DESC, s.id ASC
LIMIT %s`, strings.Join(ctes, ",\n"), vector.RRFK, vector.RRFK, vector.RRFK, kArg)

	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("vectorstore: hybrid search query: %w", err)
	}
	defer rows.Close()

	matches := make([]vector.HybridMatch, 0, q.K)
	for rows.Next() {
		var (
			id       string
			metaJSON []byte
			score    float32
			vr, fr   int
			tr       int
		)
		if err := rows.Scan(&id, &metaJSON, &score, &vr, &fr, &tr); err != nil {
			return nil, fmt.Errorf("vectorstore: hybrid scan row: %w", err)
		}
		var meta map[string]string
		if err := json.Unmarshal(metaJSON, &meta); err != nil {
			return nil, fmt.Errorf("vectorstore: hybrid unmarshal metadata id=%q: %w", id, err)
		}
		matches = append(matches, vector.HybridMatch{
			ID:          id,
			Score:       score,
			VectorRank:  vr,
			LexicalRank: fr,
			TrigramRank: tr,
			Metadata:    meta,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("vectorstore: hybrid rows error: %w", err)
	}
	return matches, nil
}

// SearchFiltered returns top-k vector matches filtered by workspaceID, namespace,
// and metadata->>'source' directly in SQL before LIMIT.
func (s *PgVectorStore) SearchFiltered(ctx context.Context, workspaceID, namespace, source string, query []float32, k int) ([]vector.Match, error) {
	ws := strings.TrimSpace(workspaceID)
	if ws == "" {
		return nil, vector.ErrEmptyWorkspace
	}
	if len(query) == 0 {
		return nil, vector.ErrEmptyQuery
	}
	if k <= 0 {
		return nil, vector.ErrInvalidK
	}
	if len(query) != vector.Dimensions {
		return nil, fmt.Errorf("vectorstore: search-filtered: %w: got %d, want %d",
			vector.ErrDimensionMismatch, len(query), vector.Dimensions)
	}

	const sqlQ = `
SELECT id, metadata, 1 - (embedding <=> $4::vector) AS score
FROM embeddings
WHERE workspace_id = $1 AND namespace = $2 AND metadata->>'source' = $3
ORDER BY embedding <=> $4::vector
LIMIT $5`

	rows, err := s.pool.Query(ctx, sqlQ, ws, namespace, source, encodePgVector(query), k)
	if err != nil {
		return nil, fmt.Errorf("vectorstore: search-filtered query: %w", err)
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
			return nil, fmt.Errorf("vectorstore: search-filtered scan: %w", err)
		}
		var meta map[string]string
		if err := json.Unmarshal(metaJSON, &meta); err != nil {
			return nil, fmt.Errorf("vectorstore: search-filtered unmarshal metadata id=%q: %w", id, err)
		}
		matches = append(matches, vector.Match{ID: id, Score: score, Metadata: meta})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("vectorstore: search-filtered rows: %w", err)
	}
	return matches, nil
}
