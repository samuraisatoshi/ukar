//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func setupEventsStore(t *testing.T) (context.Context, *postgres.PgICGEventsStore) {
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

	return ctx, postgres.NewPgICGEventsStore(pool)
}

func TestICGEventsStore_AppendAndListByEntity(t *testing.T) {
	ctx, store := setupEventsStore(t)

	created, err := store.AppendEvent(ctx, icg.EntityEvent{
		WorkspaceID: "test-ws",
		EntityID:    "prod:bucket:assets",
		Op:          icg.EventCreated,
		After:       json.RawMessage(`{"name":"assets"}`),
		Actor:       "session-abc",
	})
	if err != nil {
		t.Fatalf("append created: %v", err)
	}
	if created.ID == "" || created.OccurredAt.IsZero() {
		t.Fatalf("append must populate id/occurred_at: %+v", created)
	}

	// Ensure a distinct occurred_at ordering.
	time.Sleep(10 * time.Millisecond)

	if _, err := store.AppendEvent(ctx, icg.EntityEvent{
		WorkspaceID: "test-ws",
		EntityID:    "prod:bucket:assets",
		Op:          icg.EventUpdated,
		Before:      json.RawMessage(`{"name":"assets"}`),
		After:       json.RawMessage(`{"name":"assets","region":"US"}`),
		Actor:       "session-def",
	}); err != nil {
		t.Fatalf("append updated: %v", err)
	}

	events, err := store.ListByEntity(ctx, "test-ws", "prod:bucket:assets", 0)
	if err != nil {
		t.Fatalf("list by entity: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("want 2 events, got %d", len(events))
	}
	// Newest first: the updated event leads.
	if events[0].Op != icg.EventUpdated || events[1].Op != icg.EventCreated {
		t.Errorf("ordering wrong: %s then %s", events[0].Op, events[1].Op)
	}
	if events[0].Actor != "session-def" {
		t.Errorf("actor not persisted: %q", events[0].Actor)
	}
	if string(events[0].Before) == "" || string(events[0].After) == "" {
		t.Errorf("before/after not persisted: %+v", events[0])
	}
	if string(events[1].Before) != "" {
		t.Errorf("created event must have null before, got %q", events[1].Before)
	}
}

func TestICGEventsStore_AppendAndListByEdge(t *testing.T) {
	ctx, store := setupEventsStore(t)

	if _, err := store.AppendEvent(ctx, icg.EntityEvent{
		WorkspaceID: "test-ws",
		EdgeID:      "edge-123",
		Op:          icg.EventCreated,
		Actor:       "session-xyz",
	}); err != nil {
		t.Fatalf("append edge event: %v", err)
	}

	events, err := store.ListByEdge(ctx, "test-ws", "edge-123", 10)
	if err != nil {
		t.Fatalf("list by edge: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("want 1 edge event, got %d", len(events))
	}
	if events[0].EdgeID != "edge-123" || events[0].EntityID != "" {
		t.Errorf("edge event fields wrong: %+v", events[0])
	}

	// An unrelated entity query must not see the edge event.
	if ents, err := store.ListByEntity(ctx, "test-ws", "edge-123", 10); err != nil || len(ents) != 0 {
		t.Errorf("entity query leaked edge events: n=%d err=%v", len(ents), err)
	}
}

// TestICGEventsStore_WorkspaceIsolation_SameEntityID reproduces the
// CD-ICG-WORKSPACE-ID-MANDATORY acceptance criterion against the real
// listBy SQL (workspace_id scoped in the WHERE, before LIMIT): two
// workspaces appending events for the identical entity_id must each see
// only their own history, never the other's.
func TestICGEventsStore_WorkspaceIsolation_SameEntityID(t *testing.T) {
	ctx, store := setupEventsStore(t)

	const sharedEntityID = "prod:bucket:b1"
	if _, err := store.AppendEvent(ctx, icg.EntityEvent{
		WorkspaceID: "WS-A",
		EntityID:    sharedEntityID,
		Op:          icg.EventCreated,
		After:       json.RawMessage(`{"name":"a-owned"}`),
		Actor:       "session-a",
	}); err != nil {
		t.Fatalf("append WS-A event: %v", err)
	}
	if _, err := store.AppendEvent(ctx, icg.EntityEvent{
		WorkspaceID: "WS-B",
		EntityID:    sharedEntityID,
		Op:          icg.EventCreated,
		After:       json.RawMessage(`{"name":"b-owned"}`),
		Actor:       "session-b",
	}); err != nil {
		t.Fatalf("append WS-B event: %v", err)
	}

	eventsA, err := store.ListByEntity(ctx, "WS-A", sharedEntityID, 0)
	if err != nil {
		t.Fatalf("list WS-A: %v", err)
	}
	if len(eventsA) != 1 || eventsA[0].Actor != "session-a" {
		t.Fatalf("ListByEntity(WS-A) = %+v, want exactly the WS-A event — WS-B's event with the same entity_id must not leak in", eventsA)
	}

	eventsB, err := store.ListByEntity(ctx, "WS-B", sharedEntityID, 0)
	if err != nil {
		t.Fatalf("list WS-B: %v", err)
	}
	if len(eventsB) != 1 || eventsB[0].Actor != "session-b" {
		t.Fatalf("ListByEntity(WS-B) = %+v, want exactly the WS-B event — WS-A's event with the same entity_id must not leak in", eventsB)
	}

	// A workspace that never appended anything for this entity_id sees nothing.
	if eventsC, err := store.ListByEntity(ctx, "WS-C", sharedEntityID, 0); err != nil || len(eventsC) != 0 {
		t.Errorf("ListByEntity(WS-C) = %+v err=%v, want empty", eventsC, err)
	}
}
