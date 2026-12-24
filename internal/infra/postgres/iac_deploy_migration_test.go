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

// TestIacDeployMigrationsIntegration applies all migrations (0001-0024), asserts
// the iac_*, deploy_*, and rbac_* tables exist, rolls everything back and asserts
// they are gone, then re-applies to prove the up→down→up cycle is clean and
// idempotent.
//
// Skips cleanly when the container runtime (Podman/Docker) is unavailable.
func TestIacDeployMigrationsIntegration(t *testing.T) {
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

	iacDeployTables := []string{
		"iac_config",
		"iac_domains",
		"iac_resources",
		"iac_drift",
		"deploy_manifests",
		"deploy_pipelines",
		"deploy_pipeline_events",
		"deploy_gates",
		"rbac_policies",
	}

	// --- Phase 1: initial up (0001-0024) ---
	t.Log("applying migrations up (0001-0024)")
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations (first up): %v", err)
	}
	dmAssertTablesExist(ctx, t, pool, iacDeployTables, "after first up")
	// deploy_gates.resolved_at must be nullable (set by app on gate resolution).
	dmAssertColumnNullable(ctx, t, pool, "deploy_gates", "resolved_at", "after first up")

	// --- Phase 2: down (0024→0001) ---
	t.Log("rolling back all migrations (down)")
	if err := postgres.RunMigrationsDown(dsn); err != nil {
		t.Fatalf("RunMigrationsDown: %v", err)
	}
	dmAssertTablesAbsent(ctx, t, pool, iacDeployTables, "after down")

	// --- Phase 3: re-up (idempotency) ---
	t.Log("re-applying migrations (idempotency check)")
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations (second up): %v", err)
	}
	dmAssertTablesExist(ctx, t, pool, iacDeployTables, "after second up")

	t.Log("iac+deploy migration smoke + idempotency: PASS")
}
