//go:build integration

package cardtask_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	infracardtask "github.com/samuraisatoshi/ukar/internal/infra/cardtask"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// ctBoot spins up a pgvector:pg17 container, migrates, and returns a pool.
// Skips cleanly when no container runtime is available — same pattern as
// internal/infra/postgres's kbBoot.
func ctBoot(t *testing.T) *pgxpool.Pool {
	t.Helper()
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
		t.Fatalf("RunMigrations: %v", err)
	}
	pool, err := postgres.NewPool(ctx, postgres.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

func newTask(t *testing.T, id, cardID string) cardtask.CardTask {
	t.Helper()
	ct, err := cardtask.NewCardTask(id, cardtask.TaskContract{
		TaskID: id, CardID: cardID, CardSummary: "s",
		Unit: cardtask.Unit{Type: cardtask.UnitClass, Name: "Foo"},
	}, time.Now())
	if err != nil {
		t.Fatalf("NewCardTask: %v", err)
	}
	return ct
}

// TestAllValidated_DiscardedDoesNotBlockIntegration reproduces
// CD-CARDTASK-DISCARDED-STATE against real Postgres: a card with one
// validated task and one discarded task must be reported as fully resolved
// — the discarded task never blocks integrating the rest.
func TestAllValidated_DiscardedDoesNotBlockIntegration(t *testing.T) {
	pool := ctBoot(t)
	ctx := context.Background()
	repo := infracardtask.NewPgCardTaskRepository(pool, "ws-discard-test")

	const cardID = "CD-DISCARD-TEST"

	validated := newTask(t, "CT-VALID-1", cardID)
	if err := repo.Save(ctx, validated); err != nil {
		t.Fatalf("Save (validated-to-be): %v", err)
	}
	if err := validated.Transition(cardtask.StatusReady); err != nil {
		t.Fatalf("transition to ready: %v", err)
	}
	if err := validated.Transition(cardtask.StatusDoing); err != nil {
		t.Fatalf("transition to doing: %v", err)
	}
	if err := validated.Transition(cardtask.StatusValidated); err != nil {
		t.Fatalf("transition to validated: %v", err)
	}
	if err := repo.Update(ctx, validated); err != nil {
		t.Fatalf("Update (validated): %v", err)
	}

	discarded := newTask(t, "CT-DISCARD-1", cardID)
	if err := repo.Save(ctx, discarded); err != nil {
		t.Fatalf("Save (to-be-discarded): %v", err)
	}
	if err := discarded.Discard("superseded by a different approach", time.Now()); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	if err := repo.Update(ctx, discarded); err != nil {
		t.Fatalf("Update (discarded): %v", err)
	}

	ok, err := repo.AllValidated(ctx, cardID)
	if err != nil {
		t.Fatalf("AllValidated: %v", err)
	}
	if !ok {
		t.Fatal("AllValidated = false, want true — a discarded task must not block integration")
	}

	// The discarded row is never deleted — it stays visible for audit.
	tasks, err := repo.ListByCard(ctx, cardID)
	if err != nil {
		t.Fatalf("ListByCard: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("ListByCard = %d tasks, want 2 (discarded must be preserved)", len(tasks))
	}
	var found bool
	for _, task := range tasks {
		if task.ID == "CT-DISCARD-1" {
			found = true
			if task.Status != cardtask.StatusDiscarded {
				t.Errorf("CT-DISCARD-1 status = %q, want discarded", task.Status)
			}
			if task.DiscardedReason != "superseded by a different approach" {
				t.Errorf("DiscardedReason = %q, want the reason given at Discard time", task.DiscardedReason)
			}
			if task.DiscardedAt.IsZero() {
				t.Error("DiscardedAt must be persisted, got zero")
			}
		}
	}
	if !found {
		t.Fatal("discarded task CT-DISCARD-1 missing from ListByCard — must be preserved for audit, never deleted")
	}
}

// TestAllValidated_PendingTaskStillBlocks guards against the fix above
// over-widening: a task still in draft/ready/doing must keep blocking
// integration exactly as before.
func TestAllValidated_PendingTaskStillBlocks(t *testing.T) {
	pool := ctBoot(t)
	ctx := context.Background()
	repo := infracardtask.NewPgCardTaskRepository(pool, "ws-discard-test")

	const cardID = "CD-PENDING-TEST"
	pending := newTask(t, "CT-PENDING-1", cardID)
	if err := repo.Save(ctx, pending); err != nil {
		t.Fatalf("Save: %v", err)
	}

	ok, err := repo.AllValidated(ctx, cardID)
	if err != nil {
		t.Fatalf("AllValidated: %v", err)
	}
	if ok {
		t.Fatal("AllValidated = true, want false — a task still in draft must keep blocking integration")
	}
}
