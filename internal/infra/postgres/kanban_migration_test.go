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
)

// TestKanbanMigrationsIntegration applies all migrations (0001-0015), asserts
// the kanban tables exist, rolls everything back and asserts they are gone,
// then re-applies to prove the up→down→up cycle is clean and idempotent.
//
// Skips cleanly when the container runtime (Podman/Docker) is unavailable.
func TestKanbanMigrationsIntegration(t *testing.T) {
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

	kanbanTables := []string{
		"kb_epics",
		"kb_sprints",
		"kb_cards",
		"kb_criteria",
		"kb_dependencies",
		"kb_gates",
		"kb_columns",
	}

	// --- Phase 1: initial up (0001-0015) ---
	t.Log("applying migrations up (0001-0015)")
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations (first up): %v", err)
	}
	dmAssertTablesExist(ctx, t, pool, kanbanTables, "after first up")
	// FK columns on kb_cards must be nullable (epic_id/sprint_id SET NULL).
	dmAssertColumnNullable(ctx, t, pool, "kb_cards", "epic_id", "after first up")
	dmAssertColumnNullable(ctx, t, pool, "kb_cards", "sprint_id", "after first up")

	// --- Phase 2: down (0015→0001) ---
	t.Log("rolling back all migrations (down)")
	if err := postgres.RunMigrationsDown(dsn); err != nil {
		t.Fatalf("RunMigrationsDown: %v", err)
	}
	dmAssertTablesAbsent(ctx, t, pool, kanbanTables, "after down")

	// --- Phase 3: re-up (idempotency) ---
	t.Log("re-applying migrations (idempotency check)")
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations (second up): %v", err)
	}
	dmAssertTablesExist(ctx, t, pool, kanbanTables, "after second up")

	t.Log("kanban migration smoke + idempotency: PASS")
}
