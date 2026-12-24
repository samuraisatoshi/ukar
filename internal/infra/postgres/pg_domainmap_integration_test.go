//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// ---------------------------------------------------------------------------
// Container bootstrap helpers
// ---------------------------------------------------------------------------

// dmBoot spins up a pgvector:pg17 container, migrates, and returns the pool
// plus entity/relation repos. Skips the test cleanly if no container runtime.
func dmBoot(t *testing.T) (*pgxpool.Pool, *postgres.PgEntityRepo, *postgres.PgRelationRepo) {
	t.Helper()
	if base := os.Getenv(confTestDSNEnv); base != "" {
		pool := localDBBoot(t, base)
		return pool, postgres.NewPgEntityRepo(pool), postgres.NewPgRelationRepo(pool)
	}
	_ = os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")
	ctx := context.Background()

	ctr, err := tcpostgres.Run(ctx, "pgvector/pgvector:pg17",
		tcpostgres.WithDatabase("ukar"),
		tcpostgres.WithUsername("ukar"),
		tcpostgres.WithPassword("ukar"),
		testcontainers.WithWaitStrategy(
			wait.ForListeningPort("5432/tcp").WithStartupTimeout(120*time.Second),
		),
	)
	if err != nil {
		t.Skipf("container runtime unavailable (skip): %v", err)
	}
	t.Cleanup(func() { _ = ctr.Terminate(ctx) })

	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	pool, err := postgres.NewPool(ctx, postgres.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	t.Cleanup(pool.Close)

	return pool, postgres.NewPgEntityRepo(pool), postgres.NewPgRelationRepo(pool)
}

// testEntity builds a CodeEntity for test use.
func testEntity(fqn string, kind domainmap.EntityKind, ws string) domainmap.CodeEntity {
	e, err := domainmap.NewCodeEntity(fqn, kind, fqn, "pkg", "f.go", 1, ws, "", nil)
	if err != nil {
		panic(err)
	}
	return e
}

// testRelation builds a Relation with WorkspaceID set.
func testRelation(ws, from, to string, kind domainmap.RelationKind) domainmap.Relation {
	return domainmap.Relation{
		WorkspaceID: ws,
		From:        from,
		To:          to,
		Kind:        kind,
		Confidence:  1.0,
		Metadata:    make(map[string]string),
	}
}

// ---------------------------------------------------------------------------
// Entity repo — round-trip, upsert, delete, ErrNotFound, query v1
// ---------------------------------------------------------------------------

func TestEntityRepo_RoundTrip(t *testing.T) {
	_, er, _ := dmBoot(t)
	ctx := context.Background()

	e := testEntity("mypkg.Service", domainmap.EntityKindInterface, "ws-rt")
	if err := er.Save(ctx, e); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := er.Get(ctx, e.FQN, e.WorkspaceID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.FQN != e.FQN || got.Kind != e.Kind {
		t.Errorf("Get mismatch: %+v", got)
	}

	list, err := er.List(ctx, e.WorkspaceID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].FQN != e.FQN {
		t.Errorf("List: want [%s], got %v", e.FQN, list)
	}
}

func TestEntityRepo_Upsert(t *testing.T) {
	_, er, _ := dmBoot(t)
	ctx := context.Background()

	ws := "ws-upsert"
	e := testEntity("mypkg.Handler", domainmap.EntityKindStruct, ws)
	_ = er.Save(ctx, e)

	// Change kind, re-save — must update not duplicate.
	e.Kind = domainmap.EntityKindInterface
	_ = er.Save(ctx, e)

	list, _ := er.List(ctx, ws)
	if len(list) != 1 {
		t.Errorf("want 1 row after double-save, got %d", len(list))
	}
	if list[0].Kind != domainmap.EntityKindInterface {
		t.Errorf("kind not updated: got %q", list[0].Kind)
	}
}

func TestEntityRepo_Delete(t *testing.T) {
	_, er, _ := dmBoot(t)
	ctx := context.Background()

	e := testEntity("mypkg.Repo", domainmap.EntityKindInterface, "ws-del")
	_ = er.Save(ctx, e)
	_ = er.Delete(ctx, e.FQN, e.WorkspaceID)

	_, err := er.Get(ctx, e.FQN, e.WorkspaceID)
	if !errors.Is(err, domainmap.ErrNotFound) {
		t.Errorf("after Delete: want ErrNotFound, got %v", err)
	}
}

func TestEntityRepo_DeleteAll(t *testing.T) {
	_, er, _ := dmBoot(t)
	ctx := context.Background()

	ws := "ws-da"
	for _, fqn := range []string{"pkg.A", "pkg.B", "pkg.C"} {
		_ = er.Save(ctx, testEntity(fqn, domainmap.EntityKindFunc, ws))
	}
	_ = er.DeleteAll(ctx, ws)

	list, _ := er.List(ctx, ws)
	if len(list) != 0 {
		t.Errorf("after DeleteAll: want 0, got %d", len(list))
	}
}

func TestEntityRepo_ErrNotFound(t *testing.T) {
	_, er, _ := dmBoot(t)
	ctx := context.Background()

	_, err := er.Get(ctx, "nonexistent.FQN", "ws-404")
	if !errors.Is(err, domainmap.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

func TestEntityRepo_QueryV1_Kind(t *testing.T) {
	_, er, _ := dmBoot(t)
	ctx := context.Background()

	ws := "ws-qk"
	_ = er.Save(ctx, testEntity("pkg.MyIface", domainmap.EntityKindInterface, ws))
	_ = er.Save(ctx, testEntity("pkg.MyStruct", domainmap.EntityKindStruct, ws))
	_ = er.Save(ctx, testEntity("pkg.MyFunc", domainmap.EntityKindFunc, ws))

	got, err := er.Query(ctx, ws, "kind:interface")
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(got) != 1 || got[0].FQN != "pkg.MyIface" {
		t.Errorf("kind:interface: want [pkg.MyIface], got %v", got)
	}
}

func TestEntityRepo_QueryV1_Substring(t *testing.T) {
	_, er, _ := dmBoot(t)
	ctx := context.Background()

	ws := "ws-qs"
	_ = er.Save(ctx, testEntity("mypkg.Foo", domainmap.EntityKindFunc, ws))
	_ = er.Save(ctx, testEntity("mypkg.Bar", domainmap.EntityKindFunc, ws))
	_ = er.Save(ctx, testEntity("other.Baz", domainmap.EntityKindFunc, ws))

	got, err := er.Query(ctx, ws, "mypkg")
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("substring mypkg: want 2, got %d: %v", len(got), got)
	}
}

// The orphan-embedding cleanup moved to PgVectorPurger; its tests live in
// pg_vector_purger_integration_test.go (12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md).

func assertEmbeddingCount(ctx context.Context, t *testing.T, pool *pgxpool.Pool, id string, want int) {
	t.Helper()
	var n int
	_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM embeddings WHERE id=$1", id).Scan(&n)
	if n != want {
		t.Errorf("embedding %q: want count=%d, got %d", id, want, n)
	}
}

// dmUnitVec768 returns a 768-dim float32 vector with 1.0 at index i.
func dmUnitVec768(i int) []float32 {
	v := make([]float32, 768)
	v[i] = 1.0
	return v
}

// ---------------------------------------------------------------------------
// Relation repo — round-trip, upsert, ErrNotFound, query v1
// ---------------------------------------------------------------------------

func TestRelationRepo_RoundTrip(t *testing.T) {
	_, _, rr := dmBoot(t)
	ctx := context.Background()

	ws := "ws-rr"
	rel := testRelation(ws, "pkg.A", "pkg.B", domainmap.RelationKindCalls)
	rel.Metadata["note"] = "test"
	if err := rr.Save(ctx, rel); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := rr.Get(ctx, rel.From, rel.To, rel.Kind)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.From != rel.From || got.To != rel.To {
		t.Errorf("Get mismatch: %+v", got)
	}
	if got.Metadata["note"] != "test" {
		t.Errorf("Metadata not preserved: %v", got.Metadata)
	}

	list, _ := rr.List(ctx, ws)
	if len(list) != 1 {
		t.Errorf("List: want 1, got %d", len(list))
	}
}

func TestRelationRepo_Upsert(t *testing.T) {
	_, _, rr := dmBoot(t)
	ctx := context.Background()

	ws := "ws-ru"
	rel := testRelation(ws, "pkg.X", "pkg.Y", domainmap.RelationKindImplements)
	rel.Confidence = 0.8
	_ = rr.Save(ctx, rel)
	rel.Confidence = 0.95
	_ = rr.Save(ctx, rel)

	list, _ := rr.List(ctx, ws)
	if len(list) != 1 {
		t.Errorf("upsert: want 1 row, got %d", len(list))
	}
	if list[0].Confidence != 0.95 {
		t.Errorf("confidence not updated: got %v", list[0].Confidence)
	}
}

func TestRelationRepo_ErrNotFound(t *testing.T) {
	_, _, rr := dmBoot(t)
	ctx := context.Background()

	_, err := rr.Get(ctx, "no.such", "no.target", domainmap.RelationKindCalls)
	if !errors.Is(err, domainmap.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

func TestRelationRepo_QueryV1(t *testing.T) {
	_, _, rr := dmBoot(t)
	ctx := context.Background()

	ws := "ws-rq"
	_ = rr.Save(ctx, testRelation(ws, "pkg.A", "pkg.B", domainmap.RelationKindCalls))
	_ = rr.Save(ctx, testRelation(ws, "pkg.B", "pkg.C", domainmap.RelationKindImplements))

	got, err := rr.Query(ctx, ws, "kind:calls")
	if err != nil {
		t.Fatalf("Query kind:calls: %v", err)
	}
	if len(got) != 1 || got[0].From != "pkg.A" {
		t.Errorf("kind:calls: want [A→B], got %v", got)
	}

	got2, err := rr.Query(ctx, ws, "from:pkg.B")
	if err != nil {
		t.Fatalf("Query from:pkg.B: %v", err)
	}
	if len(got2) != 1 || got2[0].To != "pkg.C" {
		t.Errorf("from:pkg.B: want [B→C], got %v", got2)
	}
}

// ---------------------------------------------------------------------------
// Descendants — recursive CTE traversal
// ---------------------------------------------------------------------------

func TestRelationRepo_Descendants_Linear(t *testing.T) {
	_, _, rr := dmBoot(t)
	ctx := context.Background()

	// A → B → C → D
	ws := "ws-desc"
	_ = rr.Save(ctx, testRelation(ws, "A", "B", domainmap.RelationKindCalls))
	_ = rr.Save(ctx, testRelation(ws, "B", "C", domainmap.RelationKindCalls))
	_ = rr.Save(ctx, testRelation(ws, "C", "D", domainmap.RelationKindCalls))

	// depth=2: expect A→B + B→C only.
	rels, err := rr.Descendants(ctx, ws, "A", nil, 2)
	if err != nil {
		t.Fatalf("Descendants depth=2: %v", err)
	}
	if len(rels) != 2 {
		t.Errorf("depth=2: want 2 edges, got %d: %v", len(rels), rels)
	}

	// depth=10: all 3 edges.
	all, err := rr.Descendants(ctx, ws, "A", nil, 10)
	if err != nil {
		t.Fatalf("Descendants depth=10: %v", err)
	}
	if len(all) != 3 {
		t.Errorf("depth=10: want 3, got %d: %v", len(all), all)
	}
}

func TestRelationRepo_Descendants_Cycle(t *testing.T) {
	_, _, rr := dmBoot(t)
	ctx := context.Background()

	// A → B → A  (cycle)
	ws := "ws-cyc"
	_ = rr.Save(ctx, testRelation(ws, "A", "B", domainmap.RelationKindCalls))
	_ = rr.Save(ctx, testRelation(ws, "B", "A", domainmap.RelationKindCalls))

	// The walk reaches only B: the seed A is never in its own radius (CD-DOMAINMAP-INVARIANTS T07).
	rels, err := rr.Descendants(ctx, ws, "A", nil, 100)
	if err != nil {
		t.Fatalf("Descendants cycle: %v", err)
	}
	if len(rels) != 1 || rels[0].To != "B" {
		t.Errorf("cycle: want one edge that reaches B, got %d: %v", len(rels), rels)
	}
}

func TestRelationRepo_Descendants_KindFilter(t *testing.T) {
	_, _, rr := dmBoot(t)
	ctx := context.Background()

	ws := "ws-kf"
	_ = rr.Save(ctx, testRelation(ws, "A", "B", domainmap.RelationKindCalls))
	_ = rr.Save(ctx, testRelation(ws, "A", "C", domainmap.RelationKindImports))

	rels, err := rr.Descendants(ctx, ws, "A", []domainmap.RelationKind{domainmap.RelationKindCalls}, 5)
	if err != nil {
		t.Fatalf("Descendants kind filter: %v", err)
	}
	if len(rels) != 1 || rels[0].To != "B" {
		t.Errorf("kind filter: want [A→B], got %v", rels)
	}
}

func TestRelationRepo_Descendants_ZeroDepth(t *testing.T) {
	_, _, rr := dmBoot(t)
	ctx := context.Background()

	rels, err := rr.Descendants(ctx, "ws", "A", nil, 0)
	if err != nil {
		t.Fatalf("depth=0: %v", err)
	}
	if len(rels) != 0 {
		t.Errorf("depth=0: want 0, got %d", len(rels))
	}
}

// ---------------------------------------------------------------------------
// Ancestors — reverse-direction counterpart of Descendants
// ---------------------------------------------------------------------------

func TestRelationRepo_Ancestors_Linear(t *testing.T) {
	_, _, rr := dmBoot(t)
	ctx := context.Background()

	// A → B → C → D
	ws := "ws-anc-desc"
	_ = rr.Save(ctx, testRelation(ws, "A", "B", domainmap.RelationKindCalls))
	_ = rr.Save(ctx, testRelation(ws, "B", "C", domainmap.RelationKindCalls))
	_ = rr.Save(ctx, testRelation(ws, "C", "D", domainmap.RelationKindCalls))

	// Ancestors of D, depth=2: expect C→D + B→C only.
	rels, err := rr.Ancestors(ctx, ws, "D", nil, 2)
	if err != nil {
		t.Fatalf("Ancestors depth=2: %v", err)
	}
	if len(rels) != 2 {
		t.Errorf("depth=2: want 2 edges, got %d: %v", len(rels), rels)
	}

	// Ancestors of D, depth=10: all 3 edges.
	all, err := rr.Ancestors(ctx, ws, "D", nil, 10)
	if err != nil {
		t.Fatalf("Ancestors depth=10: %v", err)
	}
	if len(all) != 3 {
		t.Errorf("depth=10: want 3, got %d: %v", len(all), all)
	}
}

func TestRelationRepo_Ancestors_Cycle(t *testing.T) {
	_, _, rr := dmBoot(t)
	ctx := context.Background()

	// A → B → A  (cycle)
	ws := "ws-anc-cyc"
	_ = rr.Save(ctx, testRelation(ws, "A", "B", domainmap.RelationKindCalls))
	_ = rr.Save(ctx, testRelation(ws, "B", "A", domainmap.RelationKindCalls))

	// The walk reaches only B: the seed A is never in its own radius (CD-DOMAINMAP-INVARIANTS T07).
	rels, err := rr.Ancestors(ctx, ws, "A", nil, 100)
	if err != nil {
		t.Fatalf("Ancestors cycle: %v", err)
	}
	if len(rels) != 1 || rels[0].From != "B" {
		t.Errorf("cycle: want one edge that reaches B, got %d: %v", len(rels), rels)
	}
}

func TestRelationRepo_Ancestors_KindFilter(t *testing.T) {
	_, _, rr := dmBoot(t)
	ctx := context.Background()

	ws := "ws-anc-kf"
	_ = rr.Save(ctx, testRelation(ws, "A", "B", domainmap.RelationKindCalls))
	_ = rr.Save(ctx, testRelation(ws, "X", "B", domainmap.RelationKindImports))

	rels, err := rr.Ancestors(ctx, ws, "B", []domainmap.RelationKind{domainmap.RelationKindCalls}, 5)
	if err != nil {
		t.Fatalf("Ancestors kind filter: %v", err)
	}
	if len(rels) != 1 || rels[0].From != "A" {
		t.Errorf("kind filter: want [A→B], got %v", rels)
	}
}

func TestRelationRepo_Ancestors_ZeroDepth(t *testing.T) {
	_, _, rr := dmBoot(t)
	ctx := context.Background()

	rels, err := rr.Ancestors(ctx, "ws", "A", nil, 0)
	if err != nil {
		t.Fatalf("depth=0: %v", err)
	}
	if len(rels) != 0 {
		t.Errorf("depth=0: want 0, got %d", len(rels))
	}
}
