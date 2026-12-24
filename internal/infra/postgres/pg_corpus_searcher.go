package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// Workspace-scoped corpus search: 12-Scope-Docs/CD-DOMAINMAP-RAG-SEARCH-WORKSPACE-FILTER.md
// (Decisions 2, 3, 7 and 14). The planner is not left to choose the access path: it has no
// statistics for the metadata expression, so it would treat every workspace as tiny.

const (
	// CorpusExactMaxChunks is the largest workspace corpus searched exactly.
	CorpusExactMaxChunks = 50_000

	corpusSizeCacheTTL     = 5 * time.Minute
	corpusANNMaxScanTuples = 200_000
	corpusANNMinEfSearch   = 40
	corpusANNMaxEfSearch   = 1000
	corpusSlowSearch       = 500 * time.Millisecond
)

// CorpusStrategy is how a workspace's corpus is searched.
type CorpusStrategy string

const (
	// CorpusExact orders every chunk of the workspace by distance, reached through the partial
	// btree index: the answer is exact and always holds min(k, chunks) hits.
	CorpusExact CorpusStrategy = "exact"
	// CorpusANN walks the vector index with iterative scan until k chunks of the workspace are found.
	CorpusANN CorpusStrategy = "ann"
)

// Exact path: the first subquery selects the workspace through the predicates the partial index was
// built on and keeps only (id, distance), so even 50,000 chunks stay small and never spill to disk; the
// metadata is read for the k winners only. MATERIALIZED and the distance computed outside the ordering
// keep the vector index out of this query (scope doc, Decisions 14 and 21).
const corpusExactSQL = `
WITH ws AS MATERIALIZED (
  SELECT id, embedding <=> $2::vector AS dist FROM embeddings
  WHERE namespace = 'code' AND metadata->>'domain_map' = 'true' AND metadata->>'workspace_id' = $1::text
), nearest AS (
  SELECT id, dist FROM ws ORDER BY dist LIMIT $3
)
SELECT e.id, e.metadata, 1 - nearest.dist AS score
FROM nearest JOIN embeddings e ON e.id = nearest.id
ORDER BY nearest.dist`

// Large path: the workspace and the domain-map tag are one jsonb containment condition and the namespace
// test is written so no btree can serve it (the column concatenated with an empty string): the vector
// index is then the only index that can satisfy the ordering. Iterative scan, in strict order, keeps
// walking the index until k chunks of the workspace are found (scope doc, Decisions 14 and 17).
const corpusANNSQL = `
SELECT id, metadata, 1 - (embedding <=> $2::vector) AS score
FROM embeddings
WHERE namespace || '' = 'code' AND metadata @> $1::jsonb
ORDER BY embedding <=> $2::vector LIMIT $3`

// Bounded size count: it stops at the limit, so it never costs more than the threshold.
const corpusSizeSQL = `
SELECT count(*) FROM (
  SELECT 1 FROM embeddings
  WHERE namespace = 'code' AND metadata->>'domain_map' = 'true' AND metadata->>'workspace_id' = $1::text LIMIT $2
) s`

// PgCorpusSearcher implements domainmap.CorpusSearcher on the shared embeddings table.
type PgCorpusSearcher struct {
	pool     *pgxpool.Pool
	exactMax int
	ttl      time.Duration
	now      func() time.Time

	// pgvectorVersion reads the extension version; iterativeOK remembers a successful check.
	pgvectorVersion func(context.Context) (string, error)
	iterativeOK     atomic.Bool

	mu    sync.Mutex
	sizes map[string]corpusSize
}

type corpusSize struct {
	chunks int
	at     time.Time
}

var _ domainmap.CorpusSearcher = (*PgCorpusSearcher)(nil)

// CorpusSearchOption tunes a PgCorpusSearcher.
type CorpusSearchOption func(*PgCorpusSearcher)

// WithCorpusExactMax sets the largest workspace corpus searched exactly.
func WithCorpusExactMax(n int) CorpusSearchOption {
	return func(s *PgCorpusSearcher) { s.exactMax = n }
}

// WithCorpusSizeCacheTTL sets how long a workspace's size count is reused.
func WithCorpusSizeCacheTTL(d time.Duration) CorpusSearchOption {
	return func(s *PgCorpusSearcher) { s.ttl = d }
}

// WithCorpusClock replaces the clock the size cache reads.
func WithCorpusClock(now func() time.Time) CorpusSearchOption {
	return func(s *PgCorpusSearcher) { s.now = now }
}

// WithCorpusPgvectorVersion replaces how the extension version is read; it exists for tests.
func WithCorpusPgvectorVersion(read func(context.Context) (string, error)) CorpusSearchOption {
	return func(s *PgCorpusSearcher) { s.pgvectorVersion = read }
}

// NewPgCorpusSearcher returns a searcher; the caller owns the pool.
func NewPgCorpusSearcher(pool *pgxpool.Pool, opts ...CorpusSearchOption) *PgCorpusSearcher {
	s := &PgCorpusSearcher{
		pool: pool, exactMax: CorpusExactMaxChunks, ttl: corpusSizeCacheTTL, now: time.Now,
		sizes: make(map[string]corpusSize),
	}
	s.pgvectorVersion = s.readPgvectorVersion
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Strategy tells how workspaceID's corpus is searched right now: exactly up to the threshold, with the
// vector index above it. The size is a bounded count reused for the cache lifetime.
func (s *PgCorpusSearcher) Strategy(ctx context.Context, workspaceID string) (CorpusStrategy, error) {
	now := s.now()
	s.mu.Lock()
	if e, ok := s.sizes[workspaceID]; ok && now.Sub(e.at) < s.ttl {
		s.mu.Unlock()
		return s.strategyOf(e.chunks), nil
	}
	s.mu.Unlock()

	var chunks int
	if err := s.pool.QueryRow(ctx, corpusSizeSQL, workspaceID, s.exactMax+1).Scan(&chunks); err != nil {
		return "", fmt.Errorf("postgres: corpus search ws=%q: size count: %w", workspaceID, err)
	}
	s.mu.Lock()
	s.sizes[workspaceID] = corpusSize{chunks: chunks, at: now}
	s.mu.Unlock()
	return s.strategyOf(chunks), nil
}

func (s *PgCorpusSearcher) strategyOf(chunks int) CorpusStrategy {
	if chunks > s.exactMax {
		return CorpusANN
	}
	return CorpusExact
}

// SearchCorpus implements domainmap.CorpusSearcher.
func (s *PgCorpusSearcher) SearchCorpus(ctx context.Context, workspaceID string, query []float32, k int) ([]domainmap.CorpusHit, error) {
	if err := validateCorpusQuery(workspaceID, query, k); err != nil {
		return nil, err
	}
	strategy, err := s.Strategy(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	hits, err := s.run(ctx, strategy, workspaceID, query, k)
	if err != nil {
		return nil, err
	}
	elapsed := time.Since(start)
	level := slog.LevelDebug
	if elapsed > corpusSlowSearch {
		level = slog.LevelInfo
	}
	slog.Log(ctx, level, "corpus search", "workspace", workspaceID, "strategy", string(strategy), "k", k,
		"hits", len(hits), "elapsed", elapsed.String())
	if strategy == CorpusANN && len(hits) < k {
		// The workspace is above the exact threshold, so fewer than k hits is the approximate scan
		// falling short, not the workspace running out of chunks (scope doc, Decision 17).
		slog.Warn("corpus search returned fewer hits than asked", "workspace", workspaceID, "k", k, "hits", len(hits))
	}
	return hits, nil
}

// ExplainSearch returns the JSON plan the given strategy runs for these arguments, under the same
// settings a real search uses. It exists so operators and tests can see which index serves a search.
func (s *PgCorpusSearcher) ExplainSearch(ctx context.Context, strategy CorpusStrategy, workspaceID string, query []float32, k int) (string, error) {
	if err := validateCorpusQuery(workspaceID, query, k); err != nil {
		return "", err
	}
	var plan []byte
	err := s.inSearchTx(ctx, strategy, k, func(tx pgx.Tx) error {
		sql, args, err := corpusStatement(strategy, workspaceID, query, k)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, "EXPLAIN (FORMAT JSON) "+sql, args...).Scan(&plan)
	})
	if err != nil {
		return "", fmt.Errorf("postgres: corpus search ws=%q: explain: %w", workspaceID, err)
	}
	return string(plan), nil
}

func validateCorpusQuery(workspaceID string, query []float32, k int) error {
	if strings.TrimSpace(workspaceID) == "" {
		return fmt.Errorf("postgres: corpus search: workspace_id is required")
	}
	if len(query) == 0 {
		return vector.ErrEmptyQuery
	}
	if k <= 0 {
		return vector.ErrInvalidK
	}
	if len(query) != vector.Dimensions {
		return fmt.Errorf("postgres: corpus search: %w: got %d, want %d", vector.ErrDimensionMismatch, len(query), vector.Dimensions)
	}
	return nil
}

// corpusStatement returns the SQL and arguments of a strategy: the exact path takes the workspace as
// text, the large path as the jsonb containment document.
func corpusStatement(strategy CorpusStrategy, workspaceID string, query []float32, k int) (string, []any, error) {
	switch strategy {
	case CorpusExact:
		return corpusExactSQL, []any{workspaceID, encodePgVector(query), k}, nil
	case CorpusANN:
		doc, err := json.Marshal(map[string]string{"domain_map": "true", "workspace_id": workspaceID})
		if err != nil {
			return "", nil, fmt.Errorf("postgres: corpus search: marshal filter: %w", err)
		}
		return corpusANNSQL, []any{string(doc), encodePgVector(query), k}, nil
	}
	return "", nil, fmt.Errorf("postgres: corpus search: unknown strategy %q", strategy)
}

// inSearchTx runs fn in a read-only transaction with the settings of strategy applied with SET LOCAL,
// so they end with the transaction and never reach other queries on a pooled connection.
func (s *PgCorpusSearcher) inSearchTx(ctx context.Context, strategy CorpusStrategy, k int, fn func(pgx.Tx) error) error {
	if strategy == CorpusANN {
		if err := s.requireIterativeScan(ctx); err != nil {
			return err
		}
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	settings := []string{"SET LOCAL enable_seqscan = off"}
	if strategy == CorpusANN {
		ef := min(max(k, corpusANNMinEfSearch), corpusANNMaxEfSearch)
		settings = append(settings,
			"SET LOCAL hnsw.iterative_scan = 'strict_order'",
			fmt.Sprintf("SET LOCAL hnsw.max_scan_tuples = %d", corpusANNMaxScanTuples),
			fmt.Sprintf("SET LOCAL hnsw.ef_search = %d", ef))
	}
	for _, stmt := range settings {
		if _, err := tx.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("%s: %w", stmt, err)
		}
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PgCorpusSearcher) run(ctx context.Context, strategy CorpusStrategy, workspaceID string, query []float32, k int) ([]domainmap.CorpusHit, error) {
	var hits []domainmap.CorpusHit
	err := s.inSearchTx(ctx, strategy, k, func(tx pgx.Tx) error {
		sql, args, err := corpusStatement(strategy, workspaceID, query, k)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				id       string
				metaJSON []byte
				score    float32
			)
			if err := rows.Scan(&id, &metaJSON, &score); err != nil {
				return fmt.Errorf("scan: %w", err)
			}
			var meta map[string]string
			if err := json.Unmarshal(metaJSON, &meta); err != nil {
				return fmt.Errorf("unmarshal metadata of %q: %w", id, err)
			}
			hits = append(hits, domainmap.CorpusHit{EntityID: meta[domainmap.CorpusEntityIDKey], Content: meta[domainmap.CorpusChunkTextKey], Score: score})
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("postgres: corpus search ws=%q strategy=%s: %w", workspaceID, strategy, err)
	}
	return hits, nil
}
