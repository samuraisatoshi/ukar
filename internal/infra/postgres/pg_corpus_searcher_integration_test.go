//go:build integration

package postgres_test

// Workspace-scoped corpus search against a real (ephemeral) Postgres with pgvector. Rules under test:
// 12-Scope-Docs/CD-DOMAINMAP-RAG-SEARCH-WORKSPACE-FILTER.md (Decisions 1-3, 7, 14, 15, 17).

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

const (
	bigWS   = "big-ws"   // 20,000 chunks sitting right on the query: the neighbor that starved the others
	smallWS = "small-ws" // 400 chunks, farther from the query than every chunk of the big one
	thirdWS = "third-ws" // 30 chunks as far as the small one

	bigChunks   = 20_000
	smallChunks = 400
)

// Chunk vectors, as SQL over the series variable g: the query is the first axis; big-ws chunks sit
// within 0.05 of it, small-ws and third-ws chunks at cosine 0.6.
const (
	vecNearQuery = `ARRAY(SELECT CASE WHEN i = 1 THEN 1::real WHEN i = 2 THEN (((g % 97)::real / 97.0) * 0.05)::real ELSE 0::real END FROM generate_series(1, 768) i)::vector`
	vecFarChunk  = `ARRAY(SELECT CASE WHEN i = 1 THEN 0.6::real WHEN i = 2 + (g % 16) THEN 0.8::real WHEN i = 30 THEN ((g % 13)::real * 0.001)::real ELSE 0::real END FROM generate_series(1, 768) i)::vector`
)

func seedCorpusChunks(t *testing.T, pool *pgxpool.Pool, ws string, n int, vecExpr string) {
	t.Helper()
	q := strings.ReplaceAll(`INSERT INTO embeddings (id, workspace_id, namespace, embedding, metadata)
		SELECT $1::text || '.E' || g || '#0', '', 'code', {{VEC}},
		       jsonb_build_object('domain_map', 'true', 'workspace_id', $1::text, 'entity_id', $1::text || '.E' || g, '_text', 'chunk ' || g, '_index', '0')
		FROM generate_series(1, $2::int) g`, "{{VEC}}", vecExpr)
	mustExec(t, pool, q, ws, n)
}

type corpusFixture struct {
	pool  *pgxpool.Pool
	dsn   string
	query []float32
}

// seedSkewedCorpus builds the situation of the defect: the nearest chunks of the whole corpus all
// belong to a big workspace, and everything that must never be returned is as near as it can be.
func seedSkewedCorpus(t *testing.T) corpusFixture {
	t.Helper()
	pool, _, _ := dmBoot(t)
	seedCorpusChunks(t, pool, bigWS, bigChunks, vecNearQuery)
	seedCorpusChunks(t, pool, smallWS, smallChunks, vecFarChunk)
	seedCorpusChunks(t, pool, thirdWS, 30, vecFarChunk)

	// Rows of the small workspace that are not domain-map chunks, placed ON the query.
	putVector(t, pool, "untagged-small#0", "", "code", `{"workspace_id":"small-ws","entity_id":"small-ws.untagged","_text":"untagged"}`, vecLit(1, 0))
	putVector(t, pool, "vault-small#0", smallWS, "vault", `{"domain_map":"true","workspace_id":"small-ws","entity_id":"small-ws.vault","_text":"vault"}`, vecLit(1, 0))
	putVector(t, pool, "emb:small-ws:x", smallWS, "code", `{"workspace":"small-ws","fqn":"x"}`, vecLit(1, 0))

	query := make([]float32, 768)
	query[0] = 1
	return corpusFixture{pool: pool, dsn: pool.Config().ConnString(), query: query}
}

func scoresOf(scores []float32) []string {
	out := make([]string, len(scores))
	for i, s := range scores {
		out[i] = fmt.Sprintf("%.4f", s)
	}
	return out
}

// exactScores is the ground truth: the k best scores of a workspace by plain SQL, ordered exactly.
func exactScores(t *testing.T, pool *pgxpool.Pool, ws string, k int) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT (1 - (embedding <=> $2::vector))::float4 FROM embeddings
		WHERE namespace = 'code' AND metadata->>'domain_map' = 'true' AND metadata->>'workspace_id' = $1 ORDER BY embedding <=> $2::vector LIMIT $3`,
		ws, vecLit(1, 0), k)
	if err != nil {
		t.Fatalf("ground truth: %v", err)
	}
	defer rows.Close()
	var out []float32
	for rows.Next() {
		var s float32
		if err := rows.Scan(&s); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, s)
	}
	return scoresOf(out)
}

// statementRecorder keeps the arguments of every size-count statement a pool runs.
type statementRecorder struct {
	mu     sync.Mutex
	counts [][]any
}

func (r *statementRecorder) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if sql := strings.TrimSpace(d.SQL); strings.HasPrefix(sql, "SELECT count(*)") && strings.Contains(sql, "FROM embeddings") {
		r.mu.Lock()
		r.counts = append(r.counts, d.Args)
		r.mu.Unlock()
	}
	return ctx
}

func (r *statementRecorder) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (r *statementRecorder) n() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.counts)
}

func search(t *testing.T, s *postgres.PgCorpusSearcher, ws string, q []float32, k int) (ids []string, scores []float32) {
	t.Helper()
	hits, err := s.SearchCorpus(context.Background(), ws, q, k)
	if err != nil {
		t.Fatalf("SearchCorpus(%s): %v", ws, err)
	}
	for _, h := range hits {
		ids = append(ids, h.EntityID)
		scores = append(scores, h.Score)
	}
	return ids, scores
}

func requireOnly(t *testing.T, ids []string, prefix string) {
	t.Helper()
	for _, id := range ids {
		if !strings.HasPrefix(id, prefix) || strings.HasSuffix(id, ".untagged") || strings.HasSuffix(id, ".vault") {
			t.Fatalf("result %q does not belong to the asking workspace's corpus (%s*)", id, prefix)
		}
	}
}

func requireDescending(t *testing.T, scores []float32) {
	t.Helper()
	if !sort.SliceIsSorted(scores, func(i, j int) bool { return scores[i] > scores[j] }) {
		t.Fatalf("scores are not in descending order: %v", scores[:min(len(scores), 8)])
	}
}

// TestCorpusSearch runs the defect scenario on one seeded corpus: building and indexing 20,400
// vectors once instead of per test.
func TestCorpusSearch(t *testing.T) {
	f := seedSkewedCorpus(t)
	ctx := context.Background()

	t.Run("the seed reproduces the defect: the global top-150 holds no chunk of the small workspace", func(t *testing.T) {
		matches, err := postgres.NewVectorStore(f.pool).Search(ctx, "", f.query, 150)
		if err != nil {
			t.Fatalf("global search: %v", err)
		}
		for _, m := range matches {
			if m.Metadata["domain_map"] == "true" && m.Metadata["workspace_id"] == smallWS {
				t.Fatalf("seed is not skewed enough: %q is in the global top-150", m.ID)
			}
		}
		t.Logf("global top-150 returned %d rows, none of %s", len(matches), smallWS)
	})

	t.Run("exact path: the small workspace gets k although the big neighbor dominates the query", func(t *testing.T) {
		s := postgres.NewPgCorpusSearcher(f.pool)
		if got, err := s.Strategy(ctx, smallWS); err != nil || got != postgres.CorpusExact {
			t.Fatalf("strategy = %q, %v; want exact for %d chunks", got, err, smallChunks)
		}
		ids, scores := search(t, s, smallWS, f.query, 30)
		if len(ids) != 30 {
			t.Fatalf("got %d hits, want k=30", len(ids))
		}
		requireOnly(t, ids, smallWS+".E")
		requireDescending(t, scores)
		if got, want := scoresOf(scores), exactScores(t, f.pool, smallWS, 30); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("scores differ from the exact order:\n got  %v\n want %v", got, want)
		}
	})

	// Nothing has been analyzed yet, and the planner never has statistics for the metadata expression, so
	// each strategy is forced by the shape of its query. The plans prove which index serves it, before and
	// after the statistics are refreshed.
	t.Run("plans: the exact query uses the partial btree and never the vector index; the large one uses the vector index only", func(t *testing.T) {
		s := postgres.NewPgCorpusSearcher(f.pool)
		check := func(label string) {
			for _, ws := range []string{smallWS, bigWS} {
				exact, err := s.ExplainSearch(ctx, postgres.CorpusExact, ws, f.query, 30)
				if err != nil {
					t.Fatalf("%s: explain exact: %v", label, err)
				}
				if !strings.Contains(exact, "embeddings_corpus_ws_idx") || strings.Contains(exact, "embeddings_embedding_idx") {
					t.Fatalf("%s: exact plan for %s must use embeddings_corpus_ws_idx and not the vector index:\n%s", label, ws, exact)
				}
				ann, err := s.ExplainSearch(ctx, postgres.CorpusANN, ws, f.query, 30)
				if err != nil {
					t.Fatalf("%s: explain ann: %v", label, err)
				}
				if !strings.Contains(ann, "embeddings_embedding_idx") || strings.Contains(ann, "embeddings_corpus_ws_idx") || strings.Contains(ann, "embeddings_workspace") {
					t.Fatalf("%s: large-path plan for %s must use the vector index only:\n%s", label, ws, ann)
				}
			}
		}
		check("before ANALYZE")
		mustExec(t, f.pool, `ANALYZE embeddings`)
		check("after ANALYZE")
	})

	t.Run("isolation on the exact path: other workspaces, untagged rows, other namespaces and entity vectors are never returned", func(t *testing.T) {
		s := postgres.NewPgCorpusSearcher(f.pool)
		ids, _ := search(t, s, smallWS, f.query, 500) // more than the workspace holds
		if len(ids) != smallChunks {
			t.Fatalf("got %d hits, want exactly the workspace's %d chunks", len(ids), smallChunks)
		}
		requireOnly(t, ids, smallWS+".E")
		third, _ := search(t, s, thirdWS, f.query, 500)
		if len(third) != 30 {
			t.Fatalf("third workspace got %d hits, want its 30 chunks", len(third))
		}
		requireOnly(t, third, thirdWS+".E")
	})

	t.Run("size count: bounded at threshold+1, cached per workspace, refreshed after the TTL, exact at the edge", func(t *testing.T) {
		rec := &statementRecorder{}
		cfg := f.pool.Config().Copy()
		cfg.ConnConfig.Tracer = rec
		traced, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			t.Fatalf("traced pool: %v", err)
		}
		defer traced.Close()
		now := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
		s := postgres.NewPgCorpusSearcher(traced, postgres.WithCorpusExactMax(100), postgres.WithCorpusClock(func() time.Time { return now }))

		seedCorpusChunks(t, f.pool, "edge-100", 100, vecFarChunk)
		seedCorpusChunks(t, f.pool, "edge-101", 101, vecFarChunk)
		for ws, want := range map[string]postgres.CorpusStrategy{"edge-100": postgres.CorpusExact, "edge-101": postgres.CorpusANN, bigWS: postgres.CorpusANN} {
			if got, err := s.Strategy(ctx, ws); err != nil || got != want {
				t.Fatalf("%s: strategy %q, %v; want %q (threshold 100 is inclusive)", ws, got, err, want)
			}
		}
		if rec.n() != 3 {
			t.Fatalf("%d count statements for 3 workspaces, want 3", rec.n())
		}
		for _, args := range rec.counts {
			if args[1] != 101 {
				t.Fatalf("count limit = %v, want threshold+1 = 101: the count must stop early, never scan the whole corpus of the big workspace", args[1])
			}
		}

		for i := 0; i < 5; i++ { // repeated lookups inside the TTL cost nothing
			if _, err := s.Strategy(ctx, bigWS); err != nil {
				t.Fatalf("strategy: %v", err)
			}
		}
		if rec.n() != 3 {
			t.Fatalf("cache miss inside the TTL: %d count statements, want 3", rec.n())
		}
		now = now.Add(6 * time.Minute) // the default TTL is 5 minutes
		if _, err := s.Strategy(ctx, bigWS); err != nil {
			t.Fatalf("strategy: %v", err)
		}
		if rec.n() != 4 {
			t.Fatalf("expired entry not refreshed: %d count statements, want 4", rec.n())
		}
	})

	t.Run("bad input is rejected, never read as 'every workspace'", func(t *testing.T) {
		s := postgres.NewPgCorpusSearcher(f.pool)
		if _, err := s.SearchCorpus(ctx, " ", f.query, 10); err == nil {
			t.Error("an empty workspace must be rejected")
		}
		if _, err := s.SearchCorpus(ctx, smallWS, f.query, 0); err == nil {
			t.Error("k = 0 must be rejected")
		}
		if _, err := s.SearchCorpus(ctx, smallWS, []float32{1, 2, 3}, 10); err == nil {
			t.Error("a query of the wrong dimension must be rejected")
		}
		if _, err := s.SearchCorpus(ctx, smallWS, nil, 10); err == nil {
			t.Error("an empty query must be rejected")
		}
	})

	// Last: it drops the index. Isolation never depended on it; only speed does.
	t.Run("isolation without the index: the same answer, only slower", func(t *testing.T) {
		mustExec(t, f.pool, `DROP INDEX embeddings_corpus_ws_idx`)
		s := postgres.NewPgCorpusSearcher(f.pool)
		ids, scores := search(t, s, smallWS, f.query, 30)
		if len(ids) != 30 {
			t.Fatalf("got %d hits without the index, want 30", len(ids))
		}
		requireOnly(t, ids, smallWS+".E")
		if got, want := scoresOf(scores), exactScores(t, f.pool, smallWS, 30); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("scores differ without the index:\n got  %v\n want %v", got, want)
		}
	})
}

func vecLiteral(v []float32) string {
	parts := make([]string, len(v))
	for i, f := range v {
		parts[i] = strconv.FormatFloat(float64(f), 'g', -1, 32)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// TestCorpusSearch_LargePath covers the iterative vector-index path on an INTERLEAVED corpus, the
// regime it serves: workspaces whose chunks are spread through the same region of space, the big one
// holding most of it (scope doc, Decision 17). 8,000 chunks: big 70%, mid 20%, small 10%.
func TestCorpusSearch_LargePath(t *testing.T) {
	pool, _, _ := dmBoot(t)
	ctx := context.Background()
	mustExec(t, pool, `INSERT INTO embeddings (id, workspace_id, namespace, embedding, metadata)
		SELECT 'mix-' || w || '.E' || g || '#0', '', 'code',
		       ARRAY(SELECT CASE WHEN i <= 64 THEN sin(g * 0.7 + i * 1.3)::real ELSE 0::real END FROM generate_series(1, 768) i)::vector,
		       jsonb_build_object('domain_map', 'true', 'workspace_id', 'mix-' || w, 'entity_id', 'mix-' || w || '.E' || g, '_text', 'c' || g, '_index', '0')
		FROM (SELECT g, CASE WHEN g % 10 < 7 THEN 'big' WHEN g % 10 < 9 THEN 'mid' ELSE 'small' END AS w FROM generate_series(1, 8000) g) s`)

	query := make([]float32, 768)
	for i := 1; i <= 64; i++ {
		query[i-1] = float32(math.Sin(31337*0.7 + float64(i)*1.3))
	}
	qLit := vecLiteral(query)
	// Rows that must never come back, placed ON the query: not domain-map chunks, another namespace, an entity vector.
	putVector(t, pool, "mix-untagged#0", "", "code", `{"workspace_id":"mix-small","entity_id":"mix-small.untagged","_text":"u"}`, qLit)
	putVector(t, pool, "mix-vault#0", "mix-small", "vault", `{"domain_map":"true","workspace_id":"mix-small","entity_id":"mix-small.vault","_text":"v"}`, qLit)
	putVector(t, pool, "emb:mix-small:x", "mix-small", "code", `{"workspace":"mix-small","fqn":"x"}`, qLit)

	exactIDs := func(ws string, k int) map[string]bool {
		rows, err := pool.Query(ctx, `SELECT metadata->>'entity_id' FROM embeddings WHERE namespace = 'code' AND metadata->>'domain_map' = 'true'
			AND metadata->>'workspace_id' = $1 ORDER BY embedding <=> $2::vector LIMIT $3`, ws, qLit, k)
		if err != nil {
			t.Fatalf("ground truth: %v", err)
		}
		defer rows.Close()
		out := map[string]bool{}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatalf("scan: %v", err)
			}
			out[id] = true
		}
		return out
	}

	t.Run("a plain filtered scan starves here: the baseline the iterative scan must beat", func(t *testing.T) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		for _, s := range []string{"SET LOCAL enable_seqscan = off", "SET LOCAL hnsw.iterative_scan = 'off'", "SET LOCAL hnsw.ef_search = 40"} {
			if _, err := tx.Exec(ctx, s); err != nil {
				t.Fatalf("%s: %v", s, err)
			}
		}
		rows, err := tx.Query(ctx, `SELECT id FROM embeddings WHERE namespace || '' = 'code' AND metadata @> '{"domain_map":"true","workspace_id":"mix-small"}'::jsonb
			ORDER BY embedding <=> $1::vector LIMIT 30`, qLit)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		n := 0
		for rows.Next() {
			n++
		}
		rows.Close()
		if n >= 30 {
			t.Fatalf("setup: a plain scan returned %d hits; the corpus does not exercise the iterative scan", n)
		}
		t.Logf("a plain filtered scan (ef_search 40, iterative scan off) returns %d of 30", n)
	})

	t.Run("the large path returns k, in order, from a connection that never ran a vector query", func(t *testing.T) {
		fresh, err := pgxpool.New(ctx, pool.Config().ConnString())
		if err != nil {
			t.Fatalf("fresh pool: %v", err)
		}
		defer fresh.Close()
		s := postgres.NewPgCorpusSearcher(fresh, postgres.WithCorpusExactMax(100))
		if got, err := s.Strategy(ctx, "mix-small"); err != nil || got != postgres.CorpusANN {
			t.Fatalf("strategy = %q, %v; want ann above the threshold", got, err)
		}
		ids, scores := search(t, s, "mix-small", query, 30)
		if len(ids) != 30 {
			t.Fatalf("got %d hits, want k=30: the pgvector settings did not apply on the new connection, or the scan stopped early", len(ids))
		}
		requireOnly(t, ids, "mix-small.E")
		requireDescending(t, scores)
		truth, overlap := exactIDs("mix-small", 30), 0
		for _, id := range ids {
			if truth[id] {
				overlap++
			}
		}
		if overlap < 27 {
			t.Fatalf("only %d of the exact top-30 were found (recall too low)", overlap)
		}
	})

	t.Run("isolation on the large path: other workspaces, untagged rows, other namespaces and entity vectors are never returned", func(t *testing.T) {
		s := postgres.NewPgCorpusSearcher(pool, postgres.WithCorpusExactMax(100))
		for _, ws := range []string{"mix-small", "mix-mid", "mix-big"} {
			ids, _ := search(t, s, ws, query, 100)
			if len(ids) != 100 {
				t.Fatalf("%s: got %d hits, want 100", ws, len(ids))
			}
			requireOnly(t, ids, ws+".E")
		}
	})

	t.Run("an old pgvector fails the large path loudly and leaves the exact path alone", func(t *testing.T) {
		old := func(context.Context) (string, error) { return "0.7.4", nil }
		large := postgres.NewPgCorpusSearcher(pool, postgres.WithCorpusExactMax(100), postgres.WithCorpusPgvectorVersion(old))
		if _, err := large.SearchCorpus(ctx, "mix-small", query, 30); !errors.Is(err, postgres.ErrPgvectorTooOld) {
			t.Fatalf("large path with pgvector 0.7.4: err = %v, want ErrPgvectorTooOld, never a quietly short answer", err)
		}
		exact := postgres.NewPgCorpusSearcher(pool, postgres.WithCorpusPgvectorVersion(old))
		ids, _ := search(t, exact, "mix-small", query, 30)
		if len(ids) != 30 {
			t.Fatalf("exact path got %d hits, want 30: it needs no iterative scan and must not depend on the version", len(ids))
		}
	})

	t.Run("plans: the large query uses the vector index on this corpus too", func(t *testing.T) {
		plan, err := postgres.NewPgCorpusSearcher(pool).ExplainSearch(ctx, postgres.CorpusANN, "mix-small", query, 30)
		if err != nil {
			t.Fatalf("explain: %v", err)
		}
		if !strings.Contains(plan, "embeddings_embedding_idx") {
			t.Fatalf("large-path plan must use the vector index:\n%s", plan)
		}
	})
}

// TestMigration_CorpusWorkspaceIndexUpDownUp covers the reversibility criterion: the migration
// creates the partial index, its down drops it, and applying it again restores it.
func TestMigration_CorpusWorkspaceIndexUpDownUp(t *testing.T) {
	pool, _, _ := dmBoot(t)
	dsn := pool.Config().ConnString()
	count := func() int {
		return countRows(t, pool, `SELECT count(*) FROM pg_indexes WHERE indexname = 'embeddings_corpus_ws_idx'`)
	}
	if count() != 1 {
		t.Fatal("migration 0150 did not create embeddings_corpus_ws_idx")
	}
	def := pool.QueryRow(context.Background(), `SELECT indexdef FROM pg_indexes WHERE indexname = 'embeddings_corpus_ws_idx'`)
	var indexdef string
	if err := def.Scan(&indexdef); err != nil {
		t.Fatalf("indexdef: %v", err)
	}
	for _, want := range []string{"metadata ->> 'workspace_id'", "namespace = 'code'", "metadata ->> 'domain_map'"} {
		if !strings.Contains(indexdef, want) {
			t.Errorf("index definition %q lacks %q", indexdef, want)
		}
	}
	if err := postgres.RunMigrationsToVersion(dsn, 149); err != nil {
		t.Fatalf("down to 149: %v", err)
	}
	if count() != 0 {
		t.Fatal("the down migration must drop the index")
	}
	if err := postgres.RunMigrationsToVersion(dsn, 150); err != nil {
		t.Fatalf("up to 150: %v", err)
	}
	if count() != 1 {
		t.Fatal("applying the migration again must restore the index")
	}
}
