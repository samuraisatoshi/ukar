//go:build integration

package postgres_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres/pgtest"
)

// latestMigrationVersion is the highest numbered migration shipped in
// migrations/, read from the files themselves so that adding a migration never
// needs a matching edit here (CD-TEST-DOWNUP-ROUNDTRIP-STALE-SCHEMA).
func latestMigrationVersion(t *testing.T) int {
	t.Helper()
	return int(pgtest.LatestUpVersion(t, "migrations"))
}

// TestBootMigrate_FreshDatabaseReachesLatest reproduces the ukar-core boot path
// (CD-737): RunMigrations against a brand-new database must bring the schema to
// the latest version, leave schema_migrations as a single non-dirty row, and be
// idempotent on a second run. Guards the distribution invariant that a fresh
// install/update boots with a schema matching the binary.
//
// Skips cleanly when the container runtime (Podman/Docker) is unavailable.
func TestBootMigrate_FreshDatabaseReachesLatest(t *testing.T) {
	_ = os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")
	ctx := context.Background()
	latest := latestMigrationVersion(t)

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

	// --- boot migration on a fresh DB ---
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations (fresh boot): %v", err)
	}

	// schema_migrations must be a single, non-dirty row at the latest version.
	var rowCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&rowCount); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if rowCount != 1 {
		t.Fatalf("schema_migrations has %d rows, want 1 (golang-migrate single-row invariant)", rowCount)
	}
	var version int
	var dirty bool
	if err := pool.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations`).Scan(&version, &dirty); err != nil {
		t.Fatalf("read schema_migrations: %v", err)
	}
	if dirty {
		t.Fatalf("schema_migrations dirty after fresh boot")
	}
	if version != latest {
		t.Fatalf("schema version = %d, want %d (latest)", version, latest)
	}

	// 0061 effect must be present: kb_cards.done_at exists.
	var doneAtCols int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM information_schema.columns WHERE table_name='kb_cards' AND column_name='done_at'`,
	).Scan(&doneAtCols); err != nil {
		t.Fatalf("check done_at column: %v", err)
	}
	if doneAtCols != 1 {
		t.Fatalf("kb_cards.done_at missing after migrations (0061 not applied)")
	}

	// --- idempotency: a second boot is a clean no-op ---
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations (second boot, idempotency): %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations`).Scan(&version, &dirty); err != nil {
		t.Fatalf("read schema_migrations after second boot: %v", err)
	}
	if dirty || version != latest {
		t.Fatalf("after idempotent re-run: version=%d dirty=%v, want %d/false", version, dirty, latest)
	}
}

// TestBootMigrate_DirtySelfHeals reproduces the exact state a process killed
// mid-migration leaves behind (CD-INSTALLER-MIGRATION-DIRTY-SELFHEAL):
// schema_migrations marked dirty at version N, while the real schema is
// still at N-1 — every migration in this repo is transactional DDL/DML, so
// Postgres itself rolls back a killed migration's partial changes; only the
// golang-migrate bookkeeping row is left stale. We reproduce that exact
// state directly (migrate to N-1, then hand-mark the row dirty at N) rather
// than racing a real kill, which would be flaky by construction. A healthy
// RunMigrations must detect it, self-heal (force N-1, retry), and reach the
// latest version non-dirty, with no manual intervention.
func TestBootMigrate_DirtySelfHeals(t *testing.T) {
	_ = os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")
	ctx := context.Background()
	latest := latestMigrationVersion(t)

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

	// Reach N-1 cleanly first (schema_migrations doesn't exist until the
	// first migration runs, so this also creates it).
	if err := postgres.RunMigrationsToVersion(dsn, uint(latest-1)); err != nil {
		t.Fatalf("RunMigrationsToVersion(%d): %v", latest-1, err)
	}

	// Reproduce exactly what a process killed mid-migration-N leaves behind:
	// the row advanced to N but marked dirty, while the real schema (tables,
	// columns) is still whatever N-1 left — we never actually ran N's SQL.
	if _, err := pool.Exec(ctx,
		`UPDATE schema_migrations SET version = $1, dirty = true`, latest,
	); err != nil {
		t.Fatalf("simulate dirty state: %v", err)
	}

	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations did not self-heal a dirty schema: %v", err)
	}

	var version int
	var dirty bool
	if err := pool.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations`).Scan(&version, &dirty); err != nil {
		t.Fatalf("read schema_migrations after self-heal: %v", err)
	}
	if dirty || version != latest {
		t.Fatalf("after self-heal: version=%d dirty=%v, want %d/false", version, dirty, latest)
	}
}
