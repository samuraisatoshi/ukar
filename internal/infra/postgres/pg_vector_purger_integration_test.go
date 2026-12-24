//go:build integration

package postgres_test

// Ghost-vector purge against a real (ephemeral) Postgres. Rules under test:
// 12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// vecLit is a 768-dimension pgvector literal [a,b,0,...,0].
func vecLit(a, b float32) string {
	return fmt.Sprintf("[%g,%g%s]", a, b, strings.Repeat(",0", 766))
}

func putVector(t *testing.T, pool *pgxpool.Pool, id, ws, ns, metaJSON, vec string) {
	t.Helper()
	_, err := pool.Exec(context.Background(),
		`INSERT INTO embeddings (id, workspace_id, namespace, embedding, metadata) VALUES ($1, $2, $3, $4::vector, $5::jsonb)`,
		id, ws, ns, vec, metaJSON)
	if err != nil {
		t.Fatalf("seed vector %q: %v", id, err)
	}
}

func entityVectorMeta(ws, fqn string) string {
	return fmt.Sprintf(`{"fqn":%q,"kind":"func","workspace":%q}`, fqn, ws)
}

func corpusMeta(ws, fqn string) string {
	return fmt.Sprintf(`{"domain_map":"true","workspace_id":%q,"entity_id":%q,"entity_fqn":%q}`, ws, fqn, fqn)
}

func vectorIDs(t *testing.T, pool *pgxpool.Pool) map[string]bool {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT id FROM embeddings`)
	if err != nil {
		t.Fatalf("list vectors: %v", err)
	}
	defer rows.Close()
	ids := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan: %v", err)
		}
		ids[id] = true
	}
	return ids
}

// saveEntity persists one entity; withVector links it to its entity vector.
func saveEntity(t *testing.T, pool *pgxpool.Pool, ws, fqn string, withVector bool) {
	t.Helper()
	e := scopedEntity(fqn, fqn+".go", ws)
	if withVector {
		id := domainmap.EntityVectorID(ws, fqn)
		putVector(t, pool, id, ws, "code", entityVectorMeta(ws, fqn), vecLit(1, 0.5))
		e.EmbeddingID = id
	}
	if err := postgres.NewPgEntityRepo(pool).Save(context.Background(), e); err != nil {
		t.Fatalf("save entity %q: %v", fqn, err)
	}
}

// purgeFixture seeds one workspace with live, pending and ghost vectors of both
// populations plus every kind of vector the purge must never touch.
type purgeFixture struct {
	ws, other string
	gone      []string
	kept      []string
}

func seedPurgeFixture(t *testing.T, pool *pgxpool.Pool) purgeFixture {
	t.Helper()
	f := purgeFixture{ws: "purge-ws", other: "other-ws"}
	ws, other := f.ws, f.other

	saveEntity(t, pool, ws, "pkg.Live1", true)
	// Pending: the embedding worker already upserted the vector but not linked it yet.
	saveEntity(t, pool, ws, "pkg.Pending", false)
	putVector(t, pool, domainmap.EntityVectorID(ws, "pkg.Pending"), ws, "code", entityVectorMeta(ws, "pkg.Pending"), vecLit(1, 0))

	for _, fqn := range []string{"pkg.Gone1", "pkg.Gone2", "pkg.Gone3"} {
		id := domainmap.EntityVectorID(ws, fqn)
		putVector(t, pool, id, ws, "code", entityVectorMeta(ws, fqn), vecLit(1, 0))
		f.gone = append(f.gone, id)
	}
	for _, id := range []string{"pkg.Live1#0", "pkg.Live1#1", "pkg.Pending#0"} {
		putVector(t, pool, id, "", "code", corpusMeta(ws, strings.Split(id, "#")[0]), vecLit(1, 0))
		f.kept = append(f.kept, id)
	}
	for _, id := range []string{"pkg.Gone1#0", "pkg.Gone2#0"} {
		putVector(t, pool, id, "", "code", corpusMeta(ws, strings.Split(id, "#")[0]), vecLit(1, 0))
		f.gone = append(f.gone, id)
	}

	// Vectors that are not domain-map ghosts and must survive.
	putVector(t, pool, "vault-doc#0", ws, "vault", `{}`, vecLit(1, 0))
	putVector(t, pool, "kb-entry#0", ws, "kb", `{}`, vecLit(1, 0))
	putVector(t, pool, "tip-1", ws, "tip", `{}`, vecLit(1, 0))
	putVector(t, pool, "file-chunk#0", ws, "code", `{}`, vecLit(1, 0))
	putVector(t, pool, "untagged#0", "", "code", fmt.Sprintf(`{"workspace_id":%q,"entity_id":"nobody"}`, ws), vecLit(1, 0))
	putVector(t, pool, domainmap.EntityVectorID(other, "x.Gone"), other, "code", entityVectorMeta(other, "x.Gone"), vecLit(1, 0))
	putVector(t, pool, "other.Gone#0", "", "code", corpusMeta(other, "other.Gone"), vecLit(1, 0))
	f.kept = append(f.kept, domainmap.EntityVectorID(ws, "pkg.Live1"), domainmap.EntityVectorID(ws, "pkg.Pending"),
		"vault-doc#0", "kb-entry#0", "tip-1", "file-chunk#0", "untagged#0",
		domainmap.EntityVectorID(other, "x.Gone"), "other.Gone#0")
	return f
}

func assertVectors(t *testing.T, pool *pgxpool.Pool, f purgeFixture, wantGone bool) {
	t.Helper()
	ids := vectorIDs(t, pool)
	for _, id := range f.kept {
		if !ids[id] {
			t.Errorf("vector %q is not a ghost and must survive", id)
		}
	}
	for _, id := range f.gone {
		if wantGone && ids[id] {
			t.Errorf("ghost vector %q must be gone", id)
		}
		if !wantGone && !ids[id] {
			t.Errorf("preview must not delete %q", id)
		}
	}
}

// TestVectorPurge_RemovesOnlyGhostsOfBothPopulations covers the safety criterion:
// vault, kb, tip, untagged and other-workspace vectors survive; so do live and
// pending entity vectors.
func TestVectorPurge_RemovesOnlyGhostsOfBothPopulations(t *testing.T) {
	pool, _, _ := dmBoot(t)
	ctx := context.Background()
	f := seedPurgeFixture(t, pool)
	purger := postgres.NewPgVectorPurger(pool)

	preview, err := purger.PurgeGhostVectors(ctx, f.ws, false)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.Applied || preview.EntityVectors != 3 || preview.CorpusVectors != 2 {
		t.Errorf("preview = %+v, want not applied, 3 entity ghosts, 2 corpus ghosts", preview)
	}
	assertVectors(t, pool, f, false)

	applied, err := purger.PurgeGhostVectors(ctx, f.ws, true)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !applied.Applied || applied.EntityVectors != 3 || applied.CorpusVectors != 2 || applied.More {
		t.Errorf("apply = %+v, want applied, 3 entity ghosts, 2 corpus ghosts, no more", applied)
	}
	assertVectors(t, pool, f, true)

	again, err := purger.PurgeGhostVectors(ctx, f.ws, true)
	if err != nil || again.Total() != 0 {
		t.Errorf("second apply = %+v, err %v; want an idempotent no-op", again, err)
	}
}

func TestVectorPurge_RejectsEmptyWorkspace(t *testing.T) {
	pool, _, _ := dmBoot(t)
	if _, err := postgres.NewPgVectorPurger(pool).PurgeGhostVectors(context.Background(), " ", true); err == nil {
		t.Fatal("an empty workspace id must be rejected, not treated as every workspace")
	}
}

// TestVectorPurge_BatchesAndStaysFastWithManyEntities removes 4,500 ghosts per
// population next to 30,000 entities: foreign-key enforcement on every deleted
// vector must not scan dm_entities.
func TestVectorPurge_BatchesAndStaysFastWithManyEntities(t *testing.T) {
	pool, _, _ := dmBoot(t)
	ctx := context.Background()
	const ws = "batch-ws"
	saveEntity(t, pool, ws, "pkg.Live1", true)
	mustExec(t, pool, `INSERT INTO dm_entities (workspace_id, fqn, kind, name, package, file, line, end_line, embedding_id, metadata, content_hash)
		SELECT d.workspace_id, 'bulk.' || g, d.kind, d.name, d.package, d.file, d.line, d.end_line, NULL, d.metadata, d.content_hash
		FROM dm_entities d, generate_series(1, 30000) g WHERE d.workspace_id = $1 AND d.fqn = 'pkg.Live1'`, ws)
	mustExec(t, pool, `INSERT INTO embeddings (id, workspace_id, namespace, embedding, metadata)
		SELECT $2::text || 'ghost' || g, $1, 'code', $3::vector, '{}'::jsonb FROM generate_series(1, 4500) g`,
		ws, domainmap.EntityVectorIDPrefix(ws), vecLit(1, 0))
	mustExec(t, pool, `INSERT INTO embeddings (id, workspace_id, namespace, embedding, metadata)
		SELECT 'cg' || g || '#0', '', 'code', $2::vector,
		       jsonb_build_object('domain_map', 'true', 'workspace_id', $1::text, 'entity_id', 'cg' || g, 'entity_fqn', 'cg' || g)
		FROM generate_series(1, 4500) g`, ws, vecLit(1, 0))

	start := time.Now()
	report, err := postgres.NewPgVectorPurger(pool).PurgeGhostVectors(ctx, ws, true)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	t.Logf("purged %d entity + %d corpus ghosts next to 30,000 entities in %s", report.EntityVectors, report.CorpusVectors, elapsed)
	if report.EntityVectors != 4500 || report.CorpusVectors != 4500 || report.More {
		t.Errorf("report = %+v, want 4500 + 4500 and no more", report)
	}
	if !vectorIDs(t, pool)[domainmap.EntityVectorID(ws, "pkg.Live1")] {
		t.Error("the live entity vector must survive batching")
	}
	if elapsed > 30*time.Second {
		t.Errorf("purge took %s: deleting vectors is scanning dm_entities (missing index on embedding_id)", elapsed)
	}
}

func mustExec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("exec: %v", err)
	}
}

type fixedEmbedder struct{ vec []float32 }

var _ inference.Embedder = fixedEmbedder{}

func (f fixedEmbedder) Embed(context.Context, string) ([]float32, error) { return f.vec, nil }
func (f fixedEmbedder) EmbedBatch(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = f.vec
	}
	return out, nil
}
func (f fixedEmbedder) Dimensions() int { return len(f.vec) }

// TestSemanticQuery_ReturnsKAfterGhostsArePurged covers the search-quality
// criterion: ghosts and non-code vectors that outrank live entities must not
// shrink the k results.
func TestSemanticQuery_ReturnsKAfterGhostsArePurged(t *testing.T) {
	pool, _, _ := dmBoot(t)
	ctx := context.Background()
	const ws = "q-ws"
	for _, fqn := range []string{"live.A", "live.B", "live.C"} {
		saveEntity(t, pool, ws, fqn, true) // vectors at (1, 0.5)
	}
	for i := 1; i <= 5; i++ { // ghosts identical to the query: they rank first
		fqn := fmt.Sprintf("ghost.%d", i)
		putVector(t, pool, domainmap.EntityVectorID(ws, fqn), ws, "code", entityVectorMeta(ws, fqn), vecLit(1, 0))
	}
	for i := 1; i <= 4; i++ { // documents of the same workspace, also identical to the query
		putVector(t, pool, fmt.Sprintf("vault-doc#%d", i), ws, "vault", `{}`, vecLit(1, 0))
	}
	query := make([]float32, 768)
	query[0] = 1
	repo := postgres.NewPgEntityRepo(pool)
	svc := dmapp.NewQueryService(repo, nil, nil, nil, postgres.NewVectorStore(pool), fixedEmbedder{vec: query})

	before, err := svc.SemanticSearch(ctx, ws, "anything", 3)
	if err != nil {
		t.Fatalf("search before purge: %v", err)
	}
	if len(before) >= 3 {
		t.Fatalf("setup: %d results before the purge, the ghosts were expected to consume the k slots", len(before))
	}

	if _, err := postgres.NewPgVectorPurger(pool).PurgeGhostVectors(ctx, ws, true); err != nil {
		t.Fatalf("purge: %v", err)
	}
	after, err := svc.SemanticSearch(ctx, ws, "anything", 3)
	if err != nil {
		t.Fatalf("search after purge: %v", err)
	}
	if len(after) != 3 {
		t.Errorf("%d results after the purge, want exactly k=3 (non-code vectors of the workspace must not take slots either)", len(after))
	}
}

// TestMigration_EmbeddingIDIsIndexed guards migration 0149: without an index on
// dm_entities.embedding_id every deleted vector scans dm_entities (13.8 s for 9,000
// deletes at 30,000 entities, growing with the table).
func TestMigration_EmbeddingIDIsIndexed(t *testing.T) {
	pool, _, _ := dmBoot(t)
	n := countRows(t, pool, `SELECT count(*) FROM pg_indexes WHERE tablename = 'dm_entities' AND indexdef LIKE '%(embedding_id)%'`)
	if n != 1 {
		t.Fatalf("dm_entities has %d indexes on embedding_id, want 1", n)
	}
}
