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

// compile-time assertion: PgVectorStore must implement vector.VectorStore.
var _ vector.VectorStore = (*PgVectorStore)(nil)

// PgVectorStore is a pgvector-backed implementation of vector.VectorStore.
// It encodes float32 vectors as pgvector text literals and executes
// cosine-similarity searches via the <=> operator. No external pgvector-go
// dependency is used; all SQL is plain pgx.
type PgVectorStore struct {
	pool *pgxpool.Pool
}

// NewVectorStore returns a PgVectorStore that uses the provided pool.
// The caller owns the pool lifetime; Close is not called by the store.
func NewVectorStore(pool *pgxpool.Pool) *PgVectorStore {
	return &PgVectorStore{pool: pool}
}

// encodePgVector converts a []float32 to the pgvector text literal form
// "[v1,v2,...]" that can be cast with ::vector in SQL.
func encodePgVector(v []float32) string {
	sb := strings.Builder{}
	sb.WriteByte('[')
	for i, f := range v {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(strconv.FormatFloat(float64(f), 'g', -1, 32))
	}
	sb.WriteByte(']')
	return sb.String()
}

// marshalMetadata converts a map[string]string to JSON bytes.
// A nil map is marshalled to the literal "{}".
func marshalMetadata(m map[string]string) ([]byte, error) {
	if m == nil {
		return []byte("{}"), nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("vectorstore: marshal metadata: %w", err)
	}
	return b, nil
}

// Upsert inserts or replaces the supplied embeddings, keyed by ID.
// All items are written inside a single transaction; the transaction is
// rolled back and the error is returned if any item fails.
// A clear error is returned when an embedding's Vector field is empty.
func (s *PgVectorStore) Upsert(ctx context.Context, items ...vector.Embedding) error {
	// Validate upfront — fail fast before opening a transaction. A wrong-width
	// vector (e.g. a misconfigured embedding model) is rejected here with a
	// clear boundary error instead of an opaque pgx "expected N dimensions".
	for i, item := range items {
		if item.Namespace == "oracle" {
			return fmt.Errorf("vectorstore: item[%d] id=%q: %w", i, item.ID, vector.ErrOracleNamespaceForbidden)
		}
		if len(item.Vector) == 0 {
			return fmt.Errorf("vectorstore: item[%d] id=%q has empty vector", i, item.ID)
		}
		if len(item.Vector) != vector.Dimensions {
			return fmt.Errorf("vectorstore: item[%d] id=%q: %w: got %d, want %d",
				i, item.ID, vector.ErrDimensionMismatch, len(item.Vector), vector.Dimensions)
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("vectorstore: begin tx: %w", err)
	}
	defer func() {
		// Rollback is a no-op if the transaction has already been committed.
		_ = tx.Rollback(ctx)
	}()

	const query = `
INSERT INTO embeddings (id, workspace_id, namespace, embedding, metadata)
VALUES ($1, $2, $3, $4::vector, $5)
ON CONFLICT (id) DO UPDATE
    SET workspace_id = EXCLUDED.workspace_id,
        namespace    = EXCLUDED.namespace,
        embedding    = EXCLUDED.embedding,
        metadata     = EXCLUDED.metadata`

	for _, item := range items {
		meta, err := marshalMetadata(item.Metadata)
		if err != nil {
			return err
		}
		vecLiteral := encodePgVector(item.Vector)
		if _, err := tx.Exec(ctx, query, item.ID, item.WorkspaceID, item.Namespace, vecLiteral, meta); err != nil {
			return fmt.Errorf("vectorstore: upsert id=%q: %w", item.ID, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("vectorstore: commit: %w", err)
	}
	return nil
}

// Search returns the top-k embeddings most similar to query WITHIN workspaceID,
// using cosine similarity (1 - cosine distance). A higher score means a closer
// match. The workspace predicate is applied in SQL before LIMIT, so results
// never span tenants and a busy tenant cannot starve another's recall.
// Returns vector.ErrEmptyQuery when query is empty, vector.ErrInvalidK when
// k <= 0, and vector.ErrDimensionMismatch when len(query) != Dimensions.
func (s *PgVectorStore) Search(ctx context.Context, workspaceID string, query []float32, k int) ([]vector.Match, error) {
	if len(query) == 0 {
		return nil, vector.ErrEmptyQuery
	}
	if k <= 0 {
		return nil, vector.ErrInvalidK
	}
	if len(query) != vector.Dimensions {
		return nil, fmt.Errorf("vectorstore: search: %w: got %d, want %d",
			vector.ErrDimensionMismatch, len(query), vector.Dimensions)
	}

	const sqlQuery = `
SELECT id, metadata, 1 - (embedding <=> $2::vector) AS score
FROM embeddings
WHERE workspace_id = $1
ORDER BY embedding <=> $2::vector
LIMIT $3`

	vecLiteral := encodePgVector(query)
	rows, err := s.pool.Query(ctx, sqlQuery, workspaceID, vecLiteral, k)
	if err != nil {
		return nil, fmt.Errorf("vectorstore: search query: %w", err)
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
			return nil, fmt.Errorf("vectorstore: scan row: %w", err)
		}

		var meta map[string]string
		if err := json.Unmarshal(metaJSON, &meta); err != nil {
			return nil, fmt.Errorf("vectorstore: unmarshal metadata id=%q: %w", id, err)
		}

		matches = append(matches, vector.Match{
			ID:       id,
			Score:    score,
			Metadata: meta,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("vectorstore: rows error: %w", err)
	}

	return matches, nil
}


// SearchInWorkspace returns top-k matches filtered by workspaceID AND namespace.
// Both predicates are applied in SQL before LIMIT so results never cross
// workspace or namespace boundaries.
func (s *PgVectorStore) SearchInWorkspace(ctx context.Context, workspaceID, namespace string, query []float32, k int) ([]vector.Match, error) {
	if len(query) == 0 {
		return nil, vector.ErrEmptyQuery
	}
	if k <= 0 {
		return nil, vector.ErrInvalidK
	}
	if len(query) != vector.Dimensions {
		return nil, fmt.Errorf("vectorstore: search-workspace: %w: got %d, want %d",
			vector.ErrDimensionMismatch, len(query), vector.Dimensions)
	}

	const sqlWS = `
SELECT id, metadata, 1 - (embedding <=> $3::vector) AS score
FROM embeddings
WHERE workspace_id = $1 AND namespace = $2
ORDER BY embedding <=> $3::vector
LIMIT $4`

	vecLiteral := encodePgVector(query)
	rows, err := s.pool.Query(ctx, sqlWS, workspaceID, namespace, vecLiteral, k)
	if err != nil {
		return nil, fmt.Errorf("vectorstore: search-workspace query: %w", err)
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
			return nil, fmt.Errorf("vectorstore: scan row: %w", err)
		}
		var meta map[string]string
		if err := json.Unmarshal(metaJSON, &meta); err != nil {
			return nil, fmt.Errorf("vectorstore: unmarshal metadata id=%q: %w", id, err)
		}
		matches = append(matches, vector.Match{ID: id, Score: score, Metadata: meta})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("vectorstore: rows error: %w", err)
	}
	return matches, nil
}

// LatestIndexedAt returns the timestamp of the most recently stored embedding
// for source within workspaceID×namespace. ok=false when no matching row exists.
func (s *PgVectorStore) LatestIndexedAt(ctx context.Context, workspaceID, namespace, source string) (time.Time, bool, error) {
	const q = `
SELECT MAX(created_at) FROM embeddings
WHERE workspace_id = $1 AND namespace = $2 AND metadata->>'source' = $3`

	var ts *time.Time
	if err := s.pool.QueryRow(ctx, q, workspaceID, namespace, source).Scan(&ts); err != nil {
		return time.Time{}, false, fmt.Errorf("vectorstore: latest indexed_at: %w", err)
	}
	if ts == nil {
		return time.Time{}, false, nil
	}
	return *ts, true, nil
}
