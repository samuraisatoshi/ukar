//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// setupICGStore mirrors setupEventsStore (icg_events_store_integration_test.go)
// but returns the general-purpose PgICGStore, and also seeds icg_env_workspace
// (CD-ICG-SCHEMA-WORKSPACE-ID) so backfill-dependent assertions have a real
// env->workspace mapping to resolve against, matching production shape.
func setupICGStore(t *testing.T) (context.Context, *postgres.PgICGStore) {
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

	store := postgres.NewPgICGStore(pool)
	if err := store.UpsertEntityType(ctx, icg.EntityType{ID: "bucket", Label: "Bucket"}); err != nil {
		t.Fatalf("seed entity type: %v", err)
	}
	if err := store.UpsertRelationType(ctx, icg.RelationType{ID: "uses", Label: "Uses"}); err != nil {
		t.Fatalf("seed relation type: %v", err)
	}
	return ctx, store
}

// TestICGStore_WorkspaceID_RoundTrip reproduces the backfill/forward-write
// contract added by CD-ICG-SCHEMA-WORKSPACE-ID: UpsertEntity persists an
// explicit workspace_id, GetEntity/GetEntityByName/ListEntities all return
// it, and re-saving without workspace_id never regresses an already-set one
// (COALESCE in the ON CONFLICT clause).
func TestICGStore_WorkspaceID_RoundTrip(t *testing.T) {
	ctx, store := setupICGStore(t)

	ent := icg.Entity{ID: "dev:bucket:assets", TypeID: "bucket", Env: "dev", Name: "assets", WorkspaceID: "acme-api"}
	if err := store.UpsertEntity(ctx, ent); err != nil {
		t.Fatalf("upsert entity: %v", err)
	}

	got, err := store.GetEntity(ctx, "acme-api", "dev:bucket:assets")
	if err != nil {
		t.Fatalf("get entity: %v", err)
	}
	if got.WorkspaceID != "acme-api" {
		t.Errorf("GetEntity.WorkspaceID = %q, want acme-api", got.WorkspaceID)
	}

	byName, err := store.GetEntityByName(ctx, "acme-api", "bucket", "dev", "assets")
	if err != nil {
		t.Fatalf("get entity by name: %v", err)
	}
	if byName.WorkspaceID != "acme-api" {
		t.Errorf("GetEntityByName.WorkspaceID = %q, want acme-api", byName.WorkspaceID)
	}

	list, err := store.ListEntities(ctx, "acme-api", "dev", "", "")
	if err != nil {
		t.Fatalf("list entities: %v", err)
	}
	if len(list) != 1 || list[0].WorkspaceID != "acme-api" {
		t.Fatalf("ListEntities = %+v, want 1 entry with WorkspaceID=acme-api", list)
	}

	// Re-saving within the same workspace must not erase WorkspaceID.
	if err := store.UpsertEntity(ctx, icg.Entity{ID: "dev:bucket:assets", TypeID: "bucket", Env: "dev", Name: "assets-renamed", WorkspaceID: "acme-api"}); err != nil {
		t.Fatalf("re-upsert: %v", err)
	}
	got2, err := store.GetEntity(ctx, "acme-api", "dev:bucket:assets")
	if err != nil {
		t.Fatalf("get entity after re-upsert: %v", err)
	}
	if got2.WorkspaceID != "acme-api" {
		t.Errorf("re-upsert without workspace_id regressed it: got %q, want acme-api preserved", got2.WorkspaceID)
	}
	if got2.Name != "assets-renamed" {
		t.Errorf("re-upsert should still update other fields: Name = %q", got2.Name)
	}
}

// TestICGStore_Edge_WorkspaceID_Persisted verifies an edge's explicit
// WorkspaceID round-trips through ListEdgesFrom/ListEdgesByEnv — an edge
// only ever makes sense inside one workspace's graph (CD-ICG-WORKSPACE-ID-
// MANDATORY: the composite FK on icg_edges now enforces from_id/to_id
// belong to that same workspace at the DB level).
func TestICGStore_Edge_WorkspaceID_Persisted(t *testing.T) {
	ctx, store := setupICGStore(t)

	if err := store.UpsertEntity(ctx, icg.Entity{ID: "dev:bucket:a", TypeID: "bucket", Env: "dev", Name: "a", WorkspaceID: "acme-api"}); err != nil {
		t.Fatalf("seed from entity: %v", err)
	}
	if err := store.UpsertEntity(ctx, icg.Entity{ID: "dev:bucket:b", TypeID: "bucket", Env: "dev", Name: "b", WorkspaceID: "acme-api"}); err != nil {
		t.Fatalf("seed to entity: %v", err)
	}

	if err := store.UpsertEdge(ctx, icg.Edge{ID: "e1", WorkspaceID: "acme-api", FromID: "dev:bucket:a", ToID: "dev:bucket:b", RelationType: "uses"}); err != nil {
		t.Fatalf("upsert edge: %v", err)
	}

	edges, err := store.ListEdgesFrom(ctx, "acme-api", "dev:bucket:a")
	if err != nil {
		t.Fatalf("list edges from: %v", err)
	}
	if len(edges) != 1 || edges[0].WorkspaceID != "acme-api" {
		t.Fatalf("ListEdgesFrom = %+v, want 1 edge with WorkspaceID=acme-api", edges)
	}

	byEnv, err := store.ListEdgesByEnv(ctx, "acme-api", "dev")
	if err != nil {
		t.Fatalf("list edges by env: %v", err)
	}
	if len(byEnv) != 1 || byEnv[0].WorkspaceID != "acme-api" {
		t.Fatalf("ListEdgesByEnv = %+v, want 1 edge with WorkspaceID=acme-api", byEnv)
	}
}

// TestICGStore_WorkspaceIsolation_SameEnvDifferentWorkspace reproduces the
// CD-ICG-WORKSPACE-ID-MANDATORY acceptance criterion: "workspace A não
// consegue listar/ver entidades do workspace B via icg.entity-list mesmo
// usando o mesmo env". Two workspaces independently register an entity with
// the identical env:type:name id — neither's ListEntities/GetEntity call
// must ever see the other's row.
func TestICGStore_WorkspaceIsolation_SameEnvDifferentWorkspace(t *testing.T) {
	ctx, store := setupICGStore(t)

	const sharedID = "prod:bucket:b1"
	if err := store.UpsertEntity(ctx, icg.Entity{ID: sharedID, TypeID: "bucket", Env: "prod", Name: "b1-A", WorkspaceID: "WS-A"}); err != nil {
		t.Fatalf("seed workspace A entity: %v", err)
	}
	if err := store.UpsertEntity(ctx, icg.Entity{ID: sharedID, TypeID: "bucket", Env: "prod", Name: "b1-B", WorkspaceID: "WS-B"}); err != nil {
		t.Fatalf("seed workspace B entity: %v", err)
	}

	gotA, err := store.GetEntity(ctx, "WS-A", sharedID)
	if err != nil {
		t.Fatalf("GetEntity(WS-A): %v", err)
	}
	if gotA.Name != "b1-A" {
		t.Errorf("GetEntity(WS-A).Name = %q, want b1-A (must never read workspace B's row)", gotA.Name)
	}

	listA, err := store.ListEntities(ctx, "WS-A", "prod", "", "")
	if err != nil {
		t.Fatalf("ListEntities(WS-A): %v", err)
	}
	if len(listA) != 1 || listA[0].Name != "b1-A" {
		t.Fatalf("ListEntities(WS-A) = %+v, want exactly [b1-A] — workspace B's row with the same env must not leak in", listA)
	}

	listB, err := store.ListEntities(ctx, "WS-B", "prod", "", "")
	if err != nil {
		t.Fatalf("ListEntities(WS-B): %v", err)
	}
	if len(listB) != 1 || listB[0].Name != "b1-B" {
		t.Fatalf("ListEntities(WS-B) = %+v, want exactly [b1-B] — workspace A's row with the same env must not leak in", listB)
	}

	if _, err := store.GetEntity(ctx, "WS-C", sharedID); err == nil {
		t.Error("GetEntity for a workspace that never registered this id must return ErrEntityNotFound, not someone else's row")
	}
}

