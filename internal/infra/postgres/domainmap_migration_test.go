//go:build integration

package postgres_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestDomainmapMigrationsIntegration applies migrations 0001-0008, asserts
// all domainmap tables exist in information_schema, then rolls back and
// re-applies to prove idempotency.
//
// Skips cleanly when the container runtime (Podman/Docker) is unavailable.
func TestDomainmapMigrationsIntegration(t *testing.T) {
	// Disable Ryuk cleanup daemon — required for Podman socket environments.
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

	pool, err := postgres.NewPool(ctx, postgres.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	defer pool.Close()

	domainmapTables := []string{
		"dm_entities",
		"dm_relations",
		"dm_contracts",
		"dm_snapshots",
		"dm_views",
		"dm_scope_state",
	}

	// --- Phase 1: initial up (0001-0008) ---
	t.Log("applying migrations up (0001-0008)")
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations (first up): %v", err)
	}

	dmAssertTablesExist(ctx, t, pool, domainmapTables, "after first up")
	dmAssertTablesExist(ctx, t, pool, []string{"embeddings"}, "after first up (baseline)")
	dmAssertColumnExists(ctx, t, pool, "dm_entities", "embedding_id", "after first up")
	dmAssertColumnNullable(ctx, t, pool, "dm_scope_state", "file_list", "after first up")

	// --- Phase 2: down (0008→0001) ---
	t.Log("rolling back all migrations (down)")
	if err := postgres.RunMigrationsDown(dsn); err != nil {
		t.Fatalf("RunMigrationsDown: %v", err)
	}

	dmAssertTablesAbsent(ctx, t, pool, domainmapTables, "after down")

	// --- Phase 3: re-up (idempotency) ---
	t.Log("re-applying migrations (idempotency check)")
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations (second up): %v", err)
	}

	dmAssertTablesExist(ctx, t, pool, domainmapTables, "after second up")
	dmAssertTablesExist(ctx, t, pool, []string{"embeddings"}, "after second up (baseline)")

	t.Log("domainmap migration smoke + idempotency: PASS")
}

// ---------------------------------------------------------------------------
// Local assertion helpers (prefixed dm to avoid collision with other test files)
// ---------------------------------------------------------------------------

func dmAssertTablesExist(ctx context.Context, t *testing.T, pool *pgxpool.Pool, tables []string, phase string) {
	t.Helper()
	for _, table := range tables {
		var count int
		err := pool.QueryRow(ctx,
			"SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='public' AND table_name=$1",
			table,
		).Scan(&count)
		if err != nil {
			t.Errorf("[%s] check table %q: %v", phase, table, err)
			continue
		}
		if count != 1 {
			t.Errorf("[%s] table %q not found in information_schema", phase, table)
		}
	}
}

func dmAssertTablesAbsent(ctx context.Context, t *testing.T, pool *pgxpool.Pool, tables []string, phase string) {
	t.Helper()
	for _, table := range tables {
		var count int
		err := pool.QueryRow(ctx,
			"SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='public' AND table_name=$1",
			table,
		).Scan(&count)
		if err != nil {
			t.Errorf("[%s] check table %q: %v", phase, table, err)
			continue
		}
		if count != 0 {
			t.Errorf("[%s] table %q still present after down", phase, table)
		}
	}
}

func dmAssertColumnExists(ctx context.Context, t *testing.T, pool *pgxpool.Pool, table, column, phase string) {
	t.Helper()
	var count int
	err := pool.QueryRow(ctx,
		"SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 AND column_name=$2",
		table, column,
	).Scan(&count)
	if err != nil {
		t.Errorf("[%s] check column %s.%s: %v", phase, table, column, err)
		return
	}
	if count != 1 {
		t.Errorf("[%s] column %s.%s not found", phase, table, column)
	}
}

func dmAssertColumnNullable(ctx context.Context, t *testing.T, pool *pgxpool.Pool, table, column, phase string) {
	t.Helper()
	var nullable string
	err := pool.QueryRow(ctx,
		"SELECT is_nullable FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 AND column_name=$2",
		table, column,
	).Scan(&nullable)
	if err != nil {
		t.Errorf("[%s] nullable check %s.%s: %v", phase, table, column, err)
		return
	}
	if nullable != "YES" {
		t.Errorf("[%s] column %s.%s: expected IS_NULLABLE=YES, got %q", phase, table, column, nullable)
	}
}
