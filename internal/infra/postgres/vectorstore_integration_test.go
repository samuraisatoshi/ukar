//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/domain/vector"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// makeUnitVec returns a 768-dimensional []float32 that is 0.0 everywhere
// except at index idx where it is 1.0. The result has unit norm.
func makeUnitVec(idx int) []float32 {
	v := make([]float32, 768)
	v[idx] = 1.0
	return v
}

// makeMixedVec returns a 768-dimensional []float32 with two non-zero
// components so that the vector is "close to" the unit vector at primary but
// not identical.
func makeMixedVec(primary, secondary int, w1, w2 float32) []float32 {
	v := make([]float32, 768)
	v[primary] = w1
	v[secondary] = w2
	return v
}

// TestVectorStoreIntegration runs a full Upsert/Search lifecycle against a real
// pgvector Postgres container. It is gated by the `integration` build tag.
func TestVectorStoreIntegration(t *testing.T) {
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
		t.Fatalf("start pgvector container: %v", err)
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
	defer pool.Close()

	store := postgres.NewVectorStore(pool)

	// --- Build test embeddings ---
	// e1: unit vector at dimension 0  → id "a"
	// e2: unit vector at dimension 1  → id "b"
	// e3: mixed 0.9@dim0 + 0.1@dim1  → id "c" (should be closest to e1)
	e1 := vector.Embedding{ID: "a", Vector: makeUnitVec(0), Metadata: map[string]string{"label": "e1"}}
	e2 := vector.Embedding{ID: "b", Vector: makeUnitVec(1), Metadata: map[string]string{"label": "e2"}}
	e3 := vector.Embedding{ID: "c", Vector: makeMixedVec(0, 1, 0.9, 0.1), Metadata: map[string]string{"label": "e3"}}

	// --- Upsert three embeddings ---
	if err := store.Upsert(ctx, e1, e2, e3); err != nil {
		t.Fatalf("upsert e1/e2/e3: %v", err)
	}

	// --- Search: query similar to e1, want top-2 ---
	query := makeUnitVec(0) // identical to e1
	matches, err := store.Search(ctx, "", query, 2)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(matches))
	}
	if matches[0].ID != "a" {
		t.Errorf("expected top hit id=a, got %q", matches[0].ID)
	}
	// Scores must be descending.
	if matches[0].Score < matches[1].Score {
		t.Errorf("scores not descending: [0]=%f [1]=%f", matches[0].Score, matches[1].Score)
	}
	t.Logf("search results: [0] id=%s score=%f  [1] id=%s score=%f",
		matches[0].ID, matches[0].Score, matches[1].ID, matches[1].Score)

	// --- ON CONFLICT: upsert "a" again with changed metadata ---
	e1Updated := vector.Embedding{
		ID:       "a",
		Vector:   makeUnitVec(0),
		Metadata: map[string]string{"label": "e1-updated"},
	}
	if err := store.Upsert(ctx, e1Updated); err != nil {
		t.Fatalf("upsert e1 update: %v", err)
	}

	// Re-search and verify the metadata was actually updated.
	matches2, err := store.Search(ctx, "", query, 1)
	if err != nil {
		t.Fatalf("search after update: %v", err)
	}
	if len(matches2) == 0 {
		t.Fatal("expected at least 1 match after update, got 0")
	}
	if matches2[0].ID != "a" {
		t.Errorf("expected top id=a after update, got %q", matches2[0].ID)
	}
	if got := matches2[0].Metadata["label"]; got != "e1-updated" {
		t.Errorf("metadata not updated: want e1-updated, got %q", got)
	}

	// --- Sentinel errors ---
	_, err = store.Search(ctx, "", nil, 3)
	if !errors.Is(err, vector.ErrEmptyQuery) {
		t.Errorf("nil query: want ErrEmptyQuery, got %v", err)
	}

	_, err = store.Search(ctx, "", []float32{1}, 0)
	if !errors.Is(err, vector.ErrInvalidK) {
		t.Errorf("k=0: want ErrInvalidK, got %v", err)
	}
}

// TestVectorStore_WorkspaceScopedSearch proves CD-087's guarantees: search is
// scoped by workspace_id in SQL, so (1) results never leak across tenants and
// (2) a tenant with many nearer vectors cannot starve another tenant's recall.
func TestVectorStore_WorkspaceScopedSearch(t *testing.T) {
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
		t.Fatalf("start pgvector container: %v", err)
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
	defer pool.Close()
	store := postgres.NewVectorStore(pool)

	query := makeUnitVec(0)

	// Workspace B: 5 vectors IDENTICAL to the query (maximally near).
	for i := 0; i < 5; i++ {
		e := vector.Embedding{ID: "b" + string(rune('1'+i)), WorkspaceID: "B", Vector: makeUnitVec(0), Metadata: map[string]string{}}
		if err := store.Upsert(ctx, e); err != nil {
			t.Fatalf("upsert B[%d]: %v", i, err)
		}
	}
	// Workspace A: 2 vectors that are LESS near than B's.
	a1 := vector.Embedding{ID: "a1", WorkspaceID: "A", Vector: makeMixedVec(0, 1, 0.7, 0.3), Metadata: map[string]string{}}
	a2 := vector.Embedding{ID: "a2", WorkspaceID: "A", Vector: makeMixedVec(0, 1, 0.6, 0.4), Metadata: map[string]string{}}
	if err := store.Upsert(ctx, a1, a2); err != nil {
		t.Fatalf("upsert A: %v", err)
	}

	// Search A with k=3: without SQL scoping B's 5 nearer vectors would fill the
	// top-3 and A would get 0 (starvation + leak). With scoping, A gets exactly
	// its 2, and nothing from B.
	got, err := store.Search(ctx, "A", query, 3)
	if err != nil {
		t.Fatalf("search A: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("workspace A: want 2 results (no starvation), got %d", len(got))
	}
	for _, m := range got {
		if m.ID != "a1" && m.ID != "a2" {
			t.Errorf("cross-tenant leak: workspace A search returned %q", m.ID)
		}
	}

	// Search B returns only B's.
	gotB, err := store.Search(ctx, "B", query, 3)
	if err != nil {
		t.Fatalf("search B: %v", err)
	}
	if len(gotB) != 3 {
		t.Fatalf("workspace B: want 3 results, got %d", len(gotB))
	}
	for _, m := range gotB {
		if m.ID[0] != 'b' {
			t.Errorf("cross-tenant leak: workspace B search returned %q", m.ID)
		}
	}
}
