//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// correctionHarness runs against a throwaway Postgres container, never the
// live database, and skips when no container runtime is available.
type correctionHarness struct {
	ctx    context.Context
	store  *postgres.PgICGStore
	corr   *postgres.PgICGCorrectionStore
	events *postgres.PgICGEventsStore
}

func setupICGCorrection(t *testing.T) correctionHarness {
	t.Helper()
	ctx := context.Background()
	ctr, err := tcpostgres.Run(ctx, "pgvector/pgvector:pg16",
		tcpostgres.WithDatabase("ukar"),
		tcpostgres.WithUsername("ukar"),
		tcpostgres.WithPassword("ukar"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("5432/tcp").WithStartupTimeout(120*time.Second)),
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
	for _, ty := range []string{"bucket", "dataset", "service"} {
		if err := store.UpsertEntityType(ctx, icg.EntityType{ID: ty, Label: ty}); err != nil {
			t.Fatalf("seed type %s: %v", ty, err)
		}
	}
	if err := store.UpsertRelationType(ctx, icg.RelationType{ID: "uses", Label: "Uses"}); err != nil {
		t.Fatalf("seed relation type: %v", err)
	}
	return correctionHarness{ctx: ctx, store: store, corr: postgres.NewPgICGCorrectionStore(pool), events: postgres.NewPgICGEventsStore(pool)}
}

// seedGraph writes, in workspace ws: api -> logs (e1), logs -> worker (e2),
// logs -> logs (e3, a self-loop) and logs-archive as a child of logs.
func (h correctionHarness) seedGraph(t *testing.T, ws string) {
	t.Helper()
	for _, e := range []icg.Entity{
		{ID: "prod:bucket:logs", TypeID: "bucket", Env: "prod", Name: "logs"},
		{ID: "prod:service:api", TypeID: "service", Env: "prod", Name: "api"},
		{ID: "prod:service:worker", TypeID: "service", Env: "prod", Name: "worker"},
		{ID: "prod:bucket:logs-archive", TypeID: "bucket", Env: "prod", Name: "logs-archive", ParentID: "prod:bucket:logs"},
	} {
		e.WorkspaceID = ws
		if err := h.store.UpsertEntity(h.ctx, e); err != nil {
			t.Fatalf("seed entity %s: %v", e.ID, err)
		}
	}
	for _, e := range []icg.Edge{
		{ID: "e1", FromID: "prod:service:api", ToID: "prod:bucket:logs"},
		{ID: "e2", FromID: "prod:bucket:logs", ToID: "prod:service:worker"},
		{ID: "e3", FromID: "prod:bucket:logs", ToID: "prod:bucket:logs"},
	} {
		e.WorkspaceID, e.RelationType = ws, "uses"
		if err := h.store.UpsertEdge(h.ctx, e); err != nil {
			t.Fatalf("seed edge %s: %v", e.ID, err)
		}
	}
}

// edgeEnds returns "from>to" per edge id, for a compact comparison.
func (h correctionHarness) edgeEnds(t *testing.T, ws string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, id := range []string{"prod:bucket:logs", "prod:dataset:logs", "prod:service:api", "prod:service:worker"} {
		edges, err := h.store.ListEdgesFrom(h.ctx, ws, id)
		if err != nil {
			t.Fatalf("list edges: %v", err)
		}
		for _, e := range edges {
			out[e.ID] = e.FromID + ">" + e.ToID
		}
	}
	return out
}

func TestICGCorrection_RemoveEntityRefusesWhileLinkedAndChangesNothing(t *testing.T) {
	h := setupICGCorrection(t)
	h.seedGraph(t, "A")

	_, err := h.corr.RemoveEntity(h.ctx, "A", "prod:bucket:logs", false)
	var linked *icg.HasLinksError
	if !errors.As(err, &linked) || !errors.Is(err, icg.ErrEntityHasLinks) {
		t.Fatalf("want *HasLinksError, got %v", err)
	}
	if len(linked.EdgeIDs) != 3 || len(linked.ChildIDs) != 1 || linked.ChildIDs[0] != "prod:bucket:logs-archive" {
		t.Errorf("the refusal must name 3 edges and the child, got %+v", linked)
	}
	if _, err := h.store.GetEntity(h.ctx, "A", "prod:bucket:logs"); err != nil {
		t.Errorf("a refused removal must leave the entity, got %v", err)
	}
	if ends := h.edgeEnds(t, "A"); len(ends) != 3 {
		t.Errorf("a refused removal must leave all edges, got %v", ends)
	}
}

func TestICGCorrection_RemoveEntityCascadeIsScopedToItsWorkspace(t *testing.T) {
	h := setupICGCorrection(t)
	h.seedGraph(t, "A")
	h.seedGraph(t, "B") // same ids in another workspace

	report, err := h.corr.RemoveEntity(h.ctx, "A", "prod:bucket:logs", true)
	if err != nil {
		t.Fatalf("remove: %v", err)
	}
	if len(report.Edges) != 3 || len(report.Children) != 1 || report.Entity.Env != "prod" {
		t.Errorf("want 3 edges, 1 child and the entity as it was, got %+v", report)
	}
	if _, err := h.store.GetEntity(h.ctx, "A", "prod:bucket:logs"); !errors.Is(err, icg.ErrEntityNotFound) {
		t.Errorf("the entity must be gone from A, got %v", err)
	}
	if ends := h.edgeEnds(t, "A"); len(ends) != 0 {
		t.Errorf("A must have no edges left, got %v", ends)
	}
	if kid, err := h.store.GetEntity(h.ctx, "A", "prod:bucket:logs-archive"); err != nil || kid.ParentID != "" {
		t.Errorf("the child must survive without a parent, got %+v (%v)", kid, err)
	}

	if _, err := h.store.GetEntity(h.ctx, "B", "prod:bucket:logs"); err != nil {
		t.Errorf("workspace B's entity must be untouched, got %v", err)
	}
	if ends := h.edgeEnds(t, "B"); len(ends) != 3 {
		t.Errorf("workspace B must keep its 3 edges, got %v", ends)
	}
	if kid, err := h.store.GetEntity(h.ctx, "B", "prod:bucket:logs-archive"); err != nil || kid.ParentID != "prod:bucket:logs" {
		t.Errorf("workspace B's child must keep its parent, got %+v (%v)", kid, err)
	}
}

func TestICGCorrection_DeleteEdgeRemovesExactlyOneEdgeOfOneWorkspace(t *testing.T) {
	h := setupICGCorrection(t)
	h.seedGraph(t, "A")
	h.seedGraph(t, "B")

	edge, err := h.corr.DeleteEdge(h.ctx, "A", "e1")
	if err != nil || edge.ID != "e1" || edge.FromID != "prod:service:api" || edge.ToID != "prod:bucket:logs" {
		t.Fatalf("want e1 back as it was, got %+v (%v)", edge, err)
	}
	if ends := h.edgeEnds(t, "A"); len(ends) != 2 || ends["e1"] != "" {
		t.Errorf("A must keep only e2 and e3, got %v", ends)
	}
	if ends := h.edgeEnds(t, "B"); len(ends) != 3 {
		t.Errorf("B must keep all 3 edges, got %v", ends)
	}
	if _, err := h.corr.DeleteEdge(h.ctx, "A", "e1"); !errors.Is(err, icg.ErrEdgeNotFound) {
		t.Errorf("a second removal must be not found, got %v", err)
	}
}

func TestICGCorrection_ReplaceEntityMovesEveryEdgeDirectionAndChild(t *testing.T) {
	h := setupICGCorrection(t)
	h.seedGraph(t, "A")

	next := icg.Entity{ID: "prod:dataset:logs", TypeID: "dataset", Env: "prod", Name: "logs", ComplianceStatus: icg.StatusUnknown}
	report, err := h.corr.ReplaceEntity(h.ctx, "A", "prod:bucket:logs", next)
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if report.Old.TypeID != "bucket" || report.New.TypeID != "dataset" || len(report.Edges) != 3 || len(report.Children) != 1 {
		t.Errorf("unexpected report %+v", report)
	}
	if _, err := h.store.GetEntity(h.ctx, "A", "prod:bucket:logs"); !errors.Is(err, icg.ErrEntityNotFound) {
		t.Errorf("the old entity must be gone, got %v", err)
	}
	got := h.edgeEnds(t, "A")
	want := map[string]string{
		"e1": "prod:service:api>prod:dataset:logs",    // into the entity
		"e2": "prod:dataset:logs>prod:service:worker", // out of the entity
		"e3": "prod:dataset:logs>prod:dataset:logs",   // a self-loop
	}
	for id, ends := range want {
		if got[id] != ends {
			t.Errorf("edge %s: want %s, got %q", id, ends, got[id])
		}
	}
	if kid, err := h.store.GetEntity(h.ctx, "A", "prod:bucket:logs-archive"); err != nil || kid.ParentID != "prod:dataset:logs" {
		t.Errorf("the child must follow its parent, got %+v (%v)", kid, err)
	}
}

func TestICGCorrection_ReplaceEntityRollsBackWhenTheTargetExists(t *testing.T) {
	h := setupICGCorrection(t)
	h.seedGraph(t, "A")
	if err := h.store.UpsertEntity(h.ctx, icg.Entity{ID: "prod:dataset:logs", TypeID: "dataset", Env: "prod", Name: "logs", WorkspaceID: "A"}); err != nil {
		t.Fatalf("seed taken id: %v", err)
	}

	_, err := h.corr.ReplaceEntity(h.ctx, "A", "prod:bucket:logs", icg.Entity{ID: "prod:dataset:logs", TypeID: "dataset", Env: "prod", Name: "logs"})
	if !errors.Is(err, icg.ErrDuplicateEntity) {
		t.Fatalf("want ErrDuplicateEntity, got %v", err)
	}
	if _, err := h.store.GetEntity(h.ctx, "A", "prod:bucket:logs"); err != nil {
		t.Errorf("the original entity must survive a refused replacement, got %v", err)
	}
	if ends := h.edgeEnds(t, "A"); ends["e1"] != "prod:service:api>prod:bucket:logs" {
		t.Errorf("edges must still point at the original, got %v", ends)
	}
	if kid, err := h.store.GetEntity(h.ctx, "A", "prod:bucket:logs-archive"); err != nil || kid.ParentID != "prod:bucket:logs" {
		t.Errorf("the child must keep its original parent, got %+v (%v)", kid, err)
	}
}

func TestICGCorrection_ReplaceEntityOfAMissingEntityIsNotFound(t *testing.T) {
	h := setupICGCorrection(t)
	_, err := h.corr.ReplaceEntity(h.ctx, "A", "prod:bucket:nope", icg.Entity{ID: "prod:dataset:nope", TypeID: "dataset", Env: "prod", Name: "nope"})
	if !errors.Is(err, icg.ErrEntityNotFound) {
		t.Errorf("want ErrEntityNotFound, got %v", err)
	}
}

func TestICGCorrection_EventReasonRoundTripsAndOldRowsReadEmpty(t *testing.T) {
	h := setupICGCorrection(t)
	if _, err := h.events.AppendEvent(h.ctx, icg.EntityEvent{WorkspaceID: "A", EntityID: "prod:bucket:logs", Op: icg.EventDeleted, Actor: "session-1", Reason: "duplicate of another bucket"}); err != nil {
		t.Fatalf("append: %v", err)
	}
	if _, err := h.events.AppendEvent(h.ctx, icg.EntityEvent{WorkspaceID: "A", EntityID: "prod:bucket:logs", Op: icg.EventUpdated, Actor: "session-1"}); err != nil {
		t.Fatalf("append without reason: %v", err)
	}
	got, err := h.events.ListByEntity(h.ctx, "A", "prod:bucket:logs", 0)
	if err != nil || len(got) != 2 {
		t.Fatalf("want 2 events, got %d (%v)", len(got), err)
	}
	reasons := map[icg.EventOp]string{}
	for _, e := range got {
		reasons[e.Op] = e.Reason
	}
	if reasons[icg.EventDeleted] != "duplicate of another bucket" || reasons[icg.EventUpdated] != "" {
		t.Errorf("the reason must round-trip and stay empty for ordinary writes, got %v", reasons)
	}
}
