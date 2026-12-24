//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/domain/skilltelemetry"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func setupSkillTelemetryDB(t *testing.T) (context.Context, *postgres.PgSkillTelemetryStore) {
	t.Helper()
	ctx := context.Background()

	ctr, err := tcpostgres.Run(ctx, "pgvector/pgvector:pg16",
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
		t.Fatalf("RunMigrations: %v", err)
	}
	pool, err := postgres.NewPool(ctx, postgres.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	return ctx, postgres.NewPgSkillTelemetryStore(pool)
}

func invFixture(id, workspaceID, skillName string, at time.Time, outcome skilltelemetry.Outcome) skilltelemetry.Invocation {
	return skilltelemetry.Invocation{
		ID:          id,
		WorkspaceID: workspaceID,
		SkillName:   skillName,
		InvokedAt:   at,
		Outcome:     outcome,
	}
}

// TestPgSkillTelemetryStore_EfficacyReport covers the CD-SKILLTELEMETRY-MCP-REPORT
// AC: efficacy-report groups by skill_name, honors the [since, until) window,
// and computes success_rate over resolved (success+failure) rows only — a
// still-unknown row counts toward total but never dilutes the rate. Also
// covers workspace isolation (a second workspace's rows must never leak in).
func TestPgSkillTelemetryStore_EfficacyReport(t *testing.T) {
	ctx, store := setupSkillTelemetryDB(t)
	base := time.Now().UTC().Truncate(time.Second)

	rows := []skilltelemetry.Invocation{
		invFixture("in-1", "ws-1", "skill-a", base, skilltelemetry.OutcomeSuccess),
		invFixture("in-2", "ws-1", "skill-a", base.Add(time.Hour), skilltelemetry.OutcomeFailure),
		invFixture("in-3", "ws-1", "skill-a", base.Add(2*time.Hour), skilltelemetry.OutcomeUnknown),
		invFixture("in-4", "ws-1", "skill-b", base, skilltelemetry.OutcomeSuccess),
		// Outside [since, until) — must be excluded.
		invFixture("in-5", "ws-1", "skill-a", base.Add(-time.Hour), skilltelemetry.OutcomeSuccess),
		invFixture("in-6", "ws-1", "skill-a", base.Add(48*time.Hour), skilltelemetry.OutcomeSuccess),
		// Different workspace — must be excluded regardless of window.
		invFixture("in-7", "ws-2", "skill-a", base, skilltelemetry.OutcomeSuccess),
	}
	for _, inv := range rows {
		if err := store.Save(ctx, inv); err != nil {
			t.Fatalf("save %s: %v", inv.ID, err)
		}
	}

	since, until := base, base.Add(24*time.Hour)
	report, err := store.EfficacyReport(ctx, "ws-1", since, until)
	if err != nil {
		t.Fatalf("efficacy report: %v", err)
	}

	byName := map[string]skilltelemetry.SkillEfficacy{}
	for _, e := range report {
		byName[e.SkillName] = e
	}

	a, ok := byName["skill-a"]
	if !ok {
		t.Fatal("want skill-a in report")
	}
	if a.Total != 3 || a.Success != 1 || a.Failure != 1 {
		t.Errorf("skill-a: got total=%d success=%d failure=%d, want 3/1/1", a.Total, a.Success, a.Failure)
	}
	if a.SuccessRate != 0.5 {
		t.Errorf("skill-a: want success_rate 0.5, got %v", a.SuccessRate)
	}

	b, ok := byName["skill-b"]
	if !ok {
		t.Fatal("want skill-b in report")
	}
	if b.Total != 1 || b.Success != 1 || b.SuccessRate != 1.0 {
		t.Errorf("skill-b: got %+v, want total=1 success=1 success_rate=1.0", b)
	}

	if len(report) != 2 {
		t.Errorf("want exactly 2 skills in report (workspace/window isolation), got %d: %+v", len(report), report)
	}
}
