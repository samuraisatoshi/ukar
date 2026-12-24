//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/domain/usermodel"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func setupUserModelDB(t *testing.T) (context.Context, *postgres.PgUserModelStore) {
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

	return ctx, postgres.NewPgUserModelStore(pool)
}

func obsFixture(id, workspaceID, topic, claim string) usermodel.Observation {
	return usermodel.Observation{
		ID:          id,
		WorkspaceID: workspaceID,
		HostID:      "claude-code",
		Type:        usermodel.ObservationPreference,
		Topic:       topic,
		Claim:       claim,
		Evidence:    "integration test",
		Confidence:  0.5,
		CreatedAt:   time.Now().UTC().Truncate(time.Microsecond),
	}
}

func TestPgUserModelStore_AppendAndListActive(t *testing.T) {
	ctx, store := setupUserModelDB(t)

	ws := obsFixture("obs-ws-1", "ws-1", "editor.tabsize", "ws-1 prefers 4-space tabs")
	global := obsFixture("obs-global-1", "", "editor.tabsize", "global default: 2-space tabs")

	if _, err := store.Append(ctx, ws); err != nil {
		t.Fatalf("Append(ws): %v", err)
	}
	if _, err := store.Append(ctx, global); err != nil {
		t.Fatalf("Append(global): %v", err)
	}

	wsActive, err := store.ListActive(ctx, "ws-1", "editor.tabsize")
	if err != nil {
		t.Fatalf("ListActive(ws-1): %v", err)
	}
	if len(wsActive) != 1 || wsActive[0].ID != ws.ID {
		t.Fatalf("expected only the ws-1 row, got %+v", wsActive)
	}
	if wsActive[0].WorkspaceID != "ws-1" {
		t.Fatalf("expected WorkspaceID round-tripped as %q, got %q", "ws-1", wsActive[0].WorkspaceID)
	}

	globalActive, err := store.ListActive(ctx, "", "editor.tabsize")
	if err != nil {
		t.Fatalf("ListActive(global): %v", err)
	}
	if len(globalActive) != 1 || globalActive[0].ID != global.ID {
		t.Fatalf("expected only the global row, got %+v", globalActive)
	}
	if globalActive[0].WorkspaceID != "" {
		t.Fatalf("expected global WorkspaceID to round-trip as \"\", got %q", globalActive[0].WorkspaceID)
	}

	// A workspace never sees another partition's rows: ws-2 has nothing yet.
	other, err := store.ListActive(ctx, "ws-2", "editor.tabsize")
	if err != nil {
		t.Fatalf("ListActive(ws-2): %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("expected ws-2 partition empty, got %+v", other)
	}
}

func TestPgUserModelStore_Supersede(t *testing.T) {
	ctx, store := setupUserModelDB(t)

	loser := obsFixture("obs-loser", "ws-1", "editor.tabsize", "2-space tabs")
	winner := obsFixture("obs-winner", "ws-1", "editor.tabsize", "4-space tabs")
	if _, err := store.Append(ctx, loser); err != nil {
		t.Fatalf("Append(loser): %v", err)
	}
	if _, err := store.Append(ctx, winner); err != nil {
		t.Fatalf("Append(winner): %v", err)
	}

	if err := store.Supersede(ctx, loser.ID, winner.ID); err != nil {
		t.Fatalf("Supersede: %v", err)
	}

	active, err := store.ListActive(ctx, "ws-1", "editor.tabsize")
	if err != nil {
		t.Fatalf("ListActive: %v", err)
	}
	if len(active) != 1 || active[0].ID != winner.ID {
		t.Fatalf("expected only the winner active, got %+v", active)
	}

	if err := store.Supersede(ctx, "does-not-exist", winner.ID); err != usermodel.ErrObservationNotFound {
		t.Fatalf("expected ErrObservationNotFound for a missing id, got %v", err)
	}
}

func TestPgUserModelStore_WithTopicLock_CommitsOnSuccess(t *testing.T) {
	ctx, store := setupUserModelDB(t)

	loser := obsFixture("obs-tx-loser", "ws-1", "editor.tabsize", "2-space tabs")
	winner := obsFixture("obs-tx-winner", "ws-1", "editor.tabsize", "4-space tabs")
	if _, err := store.Append(ctx, loser); err != nil {
		t.Fatalf("Append(loser): %v", err)
	}
	if _, err := store.Append(ctx, winner); err != nil {
		t.Fatalf("Append(winner): %v", err)
	}

	err := store.WithTopicLock(ctx, "ws-1", "editor.tabsize", func(ctx context.Context, tx usermodel.Store) error {
		active, err := tx.ListActive(ctx, "ws-1", "editor.tabsize")
		if err != nil {
			return err
		}
		if len(active) != 2 {
			t.Fatalf("expected 2 active rows inside the lock, got %d", len(active))
		}
		return tx.Supersede(ctx, loser.ID, winner.ID)
	})
	if err != nil {
		t.Fatalf("WithTopicLock: %v", err)
	}

	active, err := store.ListActive(ctx, "ws-1", "editor.tabsize")
	if err != nil {
		t.Fatalf("ListActive after commit: %v", err)
	}
	if len(active) != 1 || active[0].ID != winner.ID {
		t.Fatalf("expected the supersede to be committed, got %+v", active)
	}
}

func TestPgUserModelStore_WithTopicLock_RollsBackOnError(t *testing.T) {
	ctx, store := setupUserModelDB(t)

	loser := obsFixture("obs-rb-loser", "ws-1", "editor.tabsize", "2-space tabs")
	winner := obsFixture("obs-rb-winner", "ws-1", "editor.tabsize", "4-space tabs")
	if _, err := store.Append(ctx, loser); err != nil {
		t.Fatalf("Append(loser): %v", err)
	}
	if _, err := store.Append(ctx, winner); err != nil {
		t.Fatalf("Append(winner): %v", err)
	}

	boom := context.DeadlineExceeded
	err := store.WithTopicLock(ctx, "ws-1", "editor.tabsize", func(ctx context.Context, tx usermodel.Store) error {
		if err := tx.Supersede(ctx, loser.ID, winner.ID); err != nil {
			return err
		}
		return boom
	})
	if err != boom {
		t.Fatalf("expected WithTopicLock to propagate fn's error, got %v", err)
	}

	// The Supersede inside fn must have been rolled back along with the tx.
	active, err := store.ListActive(ctx, "ws-1", "editor.tabsize")
	if err != nil {
		t.Fatalf("ListActive after rollback: %v", err)
	}
	if len(active) != 2 {
		t.Fatalf("expected both rows still active after rollback, got %+v", active)
	}
}
