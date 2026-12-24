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

// TestDomainmapReposIntegration exercises PgContractRepo, PgSnapshotRepo and
// PgViewRepo against a real pgvector Postgres container (pgvector/pgvector:pg17
// via Podman/Docker). Skips cleanly when the container runtime is unavailable.
func TestDomainmapReposIntegration(t *testing.T) {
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

	t.Run("ContractRepo", func(t *testing.T) { repoTestContract(t, ctx, pool) })
	t.Run("SnapshotRepo", func(t *testing.T) { repoTestSnapshot(t, ctx, pool) })
	t.Run("ViewRepo", func(t *testing.T) { repoTestView(t, ctx, pool) })
}

// ---------------------------------------------------------------------------
// ContractRepo sub-test
// ---------------------------------------------------------------------------

func repoTestContract(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	repo := postgres.NewContractRepo(pool)

	// --- ErrNotFound on empty store ---
	_, err := repo.Get(ctx, "no-such-id", "ws-c")
	if !errors.Is(err, domainmap.ErrNotFound) {
		t.Fatalf("Get missing: want ErrNotFound, got %v", err)
	}

	// --- Save + Get round-trip ---
	c1 := domainmap.Contract{
		ID:           "contract-1",
		WorkspaceID:  "ws-c",
		Name:         "RepositoryContract",
		InterfaceFQN: "github.com/samuraisatoshi/ukar/internal/domain/rag.Chunker",
		Metadata:     map[string]string{"severity": "high", "owner": "team-a"},
	}
	if err := repo.Save(ctx, c1); err != nil {
		t.Fatalf("Save c1: %v", err)
	}

	got, err := repo.Get(ctx, c1.ID, c1.WorkspaceID)
	if err != nil {
		t.Fatalf("Get c1: %v", err)
	}
	repoAssertContract(t, "after Save", c1, got)

	// --- List contains the saved record ---
	list, err := repo.List(ctx, "ws-c")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("List len: want 1, got %d", len(list))
	}
	repoAssertContract(t, "List[0]", c1, list[0])

	// --- Upsert idempotency: overwrite name + metadata ---
	c1v2 := domainmap.Contract{
		ID:           "contract-1",
		WorkspaceID:  "ws-c",
		Name:         "RepositoryContractV2",
		InterfaceFQN: "github.com/samuraisatoshi/ukar/internal/domain/rag.Chunker",
		Metadata:     map[string]string{"severity": "low"},
	}
	if err := repo.Save(ctx, c1v2); err != nil {
		t.Fatalf("Save c1v2 (upsert): %v", err)
	}

	gotV2, err := repo.Get(ctx, c1.ID, c1.WorkspaceID)
	if err != nil {
		t.Fatalf("Get c1v2: %v", err)
	}
	repoAssertContract(t, "after upsert", c1v2, gotV2)

	// List still has exactly one row (not two).
	list2, err := repo.List(ctx, "ws-c")
	if err != nil {
		t.Fatalf("List after upsert: %v", err)
	}
	if len(list2) != 1 {
		t.Fatalf("List after upsert len: want 1, got %d", len(list2))
	}

	// --- Delete ---
	if err := repo.Delete(ctx, c1.ID, c1.WorkspaceID); err != nil {
		t.Fatalf("Delete c1: %v", err)
	}
	_, err = repo.Get(ctx, c1.ID, c1.WorkspaceID)
	if !errors.Is(err, domainmap.ErrNotFound) {
		t.Fatalf("Get after Delete: want ErrNotFound, got %v", err)
	}

	// Deleting a non-existent record must not return an error.
	if err := repo.Delete(ctx, "phantom-id", "ws-c"); err != nil {
		t.Fatalf("Delete non-existent: unexpected error: %v", err)
	}
}

func repoAssertContract(t *testing.T, phase string, want, got domainmap.Contract) {
	t.Helper()
	if got.ID != want.ID {
		t.Errorf("[%s] ID: want %q, got %q", phase, want.ID, got.ID)
	}
	if got.WorkspaceID != want.WorkspaceID {
		t.Errorf("[%s] WorkspaceID: want %q, got %q", phase, want.WorkspaceID, got.WorkspaceID)
	}
	if got.Name != want.Name {
		t.Errorf("[%s] Name: want %q, got %q", phase, want.Name, got.Name)
	}
	if got.InterfaceFQN != want.InterfaceFQN {
		t.Errorf("[%s] InterfaceFQN: want %q, got %q", phase, want.InterfaceFQN, got.InterfaceFQN)
	}
	for k, v := range want.Metadata {
		if got.Metadata[k] != v {
			t.Errorf("[%s] Metadata[%q]: want %q, got %q", phase, k, v, got.Metadata[k])
		}
	}
}

// ---------------------------------------------------------------------------
// SnapshotRepo sub-test
// ---------------------------------------------------------------------------

func repoTestSnapshot(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	// Use a small limit (10) so ErrSnapshotTooLarge is easy to trigger.
	const limit = 10
	repo := postgres.NewSnapshotRepo(pool, limit)

	// --- ErrNotFound on empty store ---
	_, err := repo.Get(ctx, "no-such-snap", "ws-s")
	if !errors.Is(err, domainmap.ErrNotFound) {
		t.Fatalf("Get missing: want ErrNotFound, got %v", err)
	}

	// --- Save + Get round-trip ---
	now := time.Now().UTC().Truncate(time.Microsecond) // match TIMESTAMPTZ precision
	s1 := domainmap.Snapshot{
		ID:            "snap-1",
		WorkspaceID:   "ws-s",
		EntityCount:   3,
		RelationCount: 2,
		CountOnly:     false,
		CreatedAt:     now,
	}
	if err := repo.Save(ctx, s1); err != nil {
		t.Fatalf("Save s1: %v", err)
	}

	got, err := repo.Get(ctx, s1.ID, s1.WorkspaceID)
	if err != nil {
		t.Fatalf("Get s1: %v", err)
	}
	repoAssertSnapshot(t, "after Save", s1, got)

	// --- ErrSnapshotTooLarge: counts exceed limit, CountOnly=false ---
	sLarge := domainmap.Snapshot{
		ID:            "snap-large",
		WorkspaceID:   "ws-s",
		EntityCount:   limit + 1,
		RelationCount: 1,
		CountOnly:     false,
		CreatedAt:     now,
	}
	err = repo.Save(ctx, sLarge)
	if !errors.Is(err, domainmap.ErrSnapshotTooLarge) {
		t.Fatalf("Save over-limit (CountOnly=false): want ErrSnapshotTooLarge, got %v", err)
	}

	// --- CountOnly=true bypasses the size guard even when counts exceed limit ---
	sCountOnly := domainmap.Snapshot{
		ID:            "snap-count-only",
		WorkspaceID:   "ws-s",
		EntityCount:   limit + 100,
		RelationCount: limit + 100,
		CountOnly:     true,
		CreatedAt:     now,
	}
	if err := repo.Save(ctx, sCountOnly); err != nil {
		t.Fatalf("Save count-only over-limit: unexpected error: %v", err)
	}

	// --- Save a second snapshot with an older timestamp ---
	older := now.Add(-1 * time.Hour)
	s2 := domainmap.Snapshot{
		ID:            "snap-2",
		WorkspaceID:   "ws-s",
		EntityCount:   1,
		RelationCount: 1,
		CountOnly:     false,
		CreatedAt:     older,
	}
	if err := repo.Save(ctx, s2); err != nil {
		t.Fatalf("Save s2: %v", err)
	}

	// --- List ordered DESC by created_at ---
	// Expect: sCountOnly (now), s1 (now — same second, but inserted later so
	// may be equal; we only assert that s2 (older) is last).
	list, err := repo.List(ctx, "ws-s")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) < 2 {
		t.Fatalf("List len: want >=2, got %d", len(list))
	}
	// The last item must be the oldest (snap-2).
	last := list[len(list)-1]
	if last.ID != "snap-2" {
		t.Errorf("List last element: want snap-2 (oldest), got %q", last.ID)
	}
	// Verify DESC ordering holds for all consecutive pairs.
	for i := 1; i < len(list); i++ {
		if list[i].CreatedAt.After(list[i-1].CreatedAt) {
			t.Errorf("List not DESC at index %d: list[%d].CreatedAt=%v > list[%d].CreatedAt=%v",
				i, i, list[i].CreatedAt, i-1, list[i-1].CreatedAt)
		}
	}

	// --- Upsert idempotency: re-save s1 with updated counts ---
	s1v2 := s1
	s1v2.EntityCount = 5
	s1v2.RelationCount = 4
	if err := repo.Save(ctx, s1v2); err != nil {
		t.Fatalf("Save s1v2 (upsert): %v", err)
	}
	gotV2, err := repo.Get(ctx, s1.ID, s1.WorkspaceID)
	if err != nil {
		t.Fatalf("Get s1v2: %v", err)
	}
	repoAssertSnapshot(t, "after upsert", s1v2, gotV2)

	// --- Delete ---
	if err := repo.Delete(ctx, s1.ID, s1.WorkspaceID); err != nil {
		t.Fatalf("Delete s1: %v", err)
	}
	_, err = repo.Get(ctx, s1.ID, s1.WorkspaceID)
	if !errors.Is(err, domainmap.ErrNotFound) {
		t.Fatalf("Get after Delete: want ErrNotFound, got %v", err)
	}

	// Deleting a non-existent record must not return an error.
	if err := repo.Delete(ctx, "phantom-snap", "ws-s"); err != nil {
		t.Fatalf("Delete non-existent: unexpected error: %v", err)
	}
}

func repoAssertSnapshot(t *testing.T, phase string, want, got domainmap.Snapshot) {
	t.Helper()
	if got.ID != want.ID {
		t.Errorf("[%s] ID: want %q, got %q", phase, want.ID, got.ID)
	}
	if got.WorkspaceID != want.WorkspaceID {
		t.Errorf("[%s] WorkspaceID: want %q, got %q", phase, want.WorkspaceID, got.WorkspaceID)
	}
	if got.EntityCount != want.EntityCount {
		t.Errorf("[%s] EntityCount: want %d, got %d", phase, want.EntityCount, got.EntityCount)
	}
	if got.RelationCount != want.RelationCount {
		t.Errorf("[%s] RelationCount: want %d, got %d", phase, want.RelationCount, got.RelationCount)
	}
	if got.CountOnly != want.CountOnly {
		t.Errorf("[%s] CountOnly: want %v, got %v", phase, want.CountOnly, got.CountOnly)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) {
		t.Errorf("[%s] CreatedAt: want %v, got %v", phase, want.CreatedAt, got.CreatedAt)
	}
}

// ---------------------------------------------------------------------------
// ViewRepo sub-test
// ---------------------------------------------------------------------------

func repoTestView(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	repo := postgres.NewViewRepo(pool)

	// --- ErrNotFound on empty store ---
	_, err := repo.Get(ctx, "no-such-view", "ws-v")
	if !errors.Is(err, domainmap.ErrNotFound) {
		t.Fatalf("Get missing: want ErrNotFound, got %v", err)
	}

	// --- Save + Get round-trip ---
	v1 := domainmap.DomainView{
		Name:        "all-handlers",
		Query:       "MATCH (e:Entity {kind:'Handler'}) RETURN e",
		WorkspaceID: "ws-v",
	}
	if err := repo.Save(ctx, v1); err != nil {
		t.Fatalf("Save v1: %v", err)
	}

	got, err := repo.Get(ctx, v1.Name, v1.WorkspaceID)
	if err != nil {
		t.Fatalf("Get v1: %v", err)
	}
	repoAssertView(t, "after Save", v1, got)

	// --- List contains the saved view ---
	list, err := repo.List(ctx, "ws-v")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("List len: want 1, got %d", len(list))
	}
	repoAssertView(t, "List[0]", v1, list[0])

	// --- Upsert idempotency: same (workspace_id, name), different query ---
	v1v2 := domainmap.DomainView{
		Name:        "all-handlers",
		Query:       "MATCH (e:Entity {kind:'Handler'}) WHERE e.exported=true RETURN e",
		WorkspaceID: "ws-v",
	}
	if err := repo.Save(ctx, v1v2); err != nil {
		t.Fatalf("Save v1v2 (upsert): %v", err)
	}
	gotV2, err := repo.Get(ctx, v1.Name, v1.WorkspaceID)
	if err != nil {
		t.Fatalf("Get v1v2: %v", err)
	}
	repoAssertView(t, "after upsert", v1v2, gotV2)

	// List still has exactly one row.
	list2, err := repo.List(ctx, "ws-v")
	if err != nil {
		t.Fatalf("List after upsert: %v", err)
	}
	if len(list2) != 1 {
		t.Fatalf("List after upsert len: want 1, got %d", len(list2))
	}

	// --- Save a second view in the same workspace ---
	v2 := domainmap.DomainView{
		Name:        "all-repos",
		Query:       "MATCH (e:Entity {kind:'Repository'}) RETURN e",
		WorkspaceID: "ws-v",
	}
	if err := repo.Save(ctx, v2); err != nil {
		t.Fatalf("Save v2: %v", err)
	}
	list3, err := repo.List(ctx, "ws-v")
	if err != nil {
		t.Fatalf("List after second save: %v", err)
	}
	if len(list3) != 2 {
		t.Fatalf("List after second save len: want 2, got %d", len(list3))
	}

	// --- Delete ---
	if err := repo.Delete(ctx, v1.Name, v1.WorkspaceID); err != nil {
		t.Fatalf("Delete v1: %v", err)
	}
	_, err = repo.Get(ctx, v1.Name, v1.WorkspaceID)
	if !errors.Is(err, domainmap.ErrNotFound) {
		t.Fatalf("Get after Delete: want ErrNotFound, got %v", err)
	}

	// Deleting a non-existent view must not return an error.
	if err := repo.Delete(ctx, "phantom-view", "ws-v"); err != nil {
		t.Fatalf("Delete non-existent: unexpected error: %v", err)
	}
}

func repoAssertView(t *testing.T, phase string, want, got domainmap.DomainView) {
	t.Helper()
	if got.Name != want.Name {
		t.Errorf("[%s] Name: want %q, got %q", phase, want.Name, got.Name)
	}
	if got.WorkspaceID != want.WorkspaceID {
		t.Errorf("[%s] WorkspaceID: want %q, got %q", phase, want.WorkspaceID, got.WorkspaceID)
	}
	if got.Query != want.Query {
		t.Errorf("[%s] Query: want %q, got %q", phase, want.Query, got.Query)
	}
}
