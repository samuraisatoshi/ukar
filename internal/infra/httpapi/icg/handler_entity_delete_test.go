//go:build integration

package icghttp_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	icghttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// fakeAuditStore is a minimal icg.EventStore recording appended events.
type fakeAuditStore struct{ events []icg.EntityEvent }

func (f *fakeAuditStore) AppendEvent(_ context.Context, e icg.EntityEvent) (icg.EntityEvent, error) {
	e.OccurredAt = time.Now()
	f.events = append(f.events, e)
	return e, nil
}
func (f *fakeAuditStore) ListByEntity(_ context.Context, workspaceID, entityID string, _ int) ([]icg.EntityEvent, error) {
	var out []icg.EntityEvent
	for _, e := range f.events {
		if e.WorkspaceID == workspaceID && e.EntityID == entityID {
			out = append(out, e)
		}
	}
	return out, nil
}
func (f *fakeAuditStore) ListByEdge(_ context.Context, _, _ string, _ int) ([]icg.EntityEvent, error) {
	return nil, nil
}

func setupEntityDeleteHandlers(t *testing.T) (*icghttp.ICGHandlers, *postgres.PgICGStore, *fakeAuditStore) {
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
	policyStore := postgres.NewPgICGPolicyStore(pool)
	svc := icgapp.NewService(store, policyStore)
	audit := &fakeAuditStore{}
	svc.SetEventStore(audit)
	svc.SetCorrectionStore(postgres.NewPgICGCorrectionStore(pool))

	h := icghttp.NewICGHandlers(svc, "test-session")
	return h, store, audit
}

// TestEntityDeleteE2E verifies DELETE cascades to edges (FK ON DELETE CASCADE)
// and preserves the audit trail (EventDeleted with the pre-delete snapshot).
func TestEntityDeleteE2E(t *testing.T) {
	h, store, audit := setupEntityDeleteHandlers(t)
	ctx := context.Background()
	mux := http.NewServeMux()
	h.Register(mux)

	_ = store.UpsertEntityType(ctx, icg.EntityType{ID: "service", Label: "Service"})
	_ = store.UpsertRelationType(ctx, icg.RelationType{ID: "depends_on", Label: "Depends On"})

	// Every call below relies on X-Ukar-Workspace rather than a body
	// workspace_id field — resolveWorkspace never falls back to bootWS
	// (CD-ICG-WORKSPACE-ID-MANDATORY), so this header is what keeps every
	// request from failing closed with "workspace_id is required".
	const testWS = "test-ws"
	post := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("X-Ukar-Workspace", testWS)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. Register the entity under test plus two neighbours for edges.
	if rec := post("/tools/icg.entity-register", `{"id":"svc-to-delete","type_id":"service","env":"test","name":"svc-to-delete"}`); rec.Code != http.StatusCreated {
		t.Fatalf("entity-register svc-to-delete: status=%d, body=%s", rec.Code, rec.Body.String())
	}
	for _, id := range []string{"dep1", "dep2"} {
		if rec := post("/tools/icg.entity-register", `{"id":"`+id+`","type_id":"service","env":"test","name":"`+id+`"}`); rec.Code != http.StatusCreated {
			t.Fatalf("entity-register %s: status=%d, body=%s", id, rec.Code, rec.Body.String())
		}
	}

	// 2. Link 2 edges touching the entity under test: one outgoing, one incoming.
	if rec := post("/tools/icg.edge-link", `{"id":"ed-out","from_id":"svc-to-delete","to_id":"dep1","relation_type":"depends_on"}`); rec.Code != http.StatusCreated {
		t.Fatalf("edge-link out: status=%d, body=%s", rec.Code, rec.Body.String())
	}
	if rec := post("/tools/icg.edge-link", `{"id":"ed-in","from_id":"dep2","to_id":"svc-to-delete","relation_type":"depends_on"}`); rec.Code != http.StatusCreated {
		t.Fatalf("edge-link in: status=%d, body=%s", rec.Code, rec.Body.String())
	}

	edgesFrom, _ := store.ListEdgesFrom(ctx, testWS, "svc-to-delete")
	edgesTo, _ := store.ListEdgesTo(ctx, testWS, "svc-to-delete")
	if len(edgesFrom) != 1 || len(edgesTo) != 1 {
		t.Fatalf("before delete: edgesFrom=%d edgesTo=%d, want 1 each", len(edgesFrom), len(edgesTo))
	}

	// 3. Without a reason the removal is refused.
	if rec := post("/tools/icg.entity-delete", `{"entity_id":"svc-to-delete"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("entity-delete without reason: status=%d, want 400, body=%s", rec.Code, rec.Body.String())
	}

	// 4. With a reason but no cascade it is refused while edges remain, and
	// the refusal names them. Nothing changes.
	rec := post("/tools/icg.entity-delete", `{"entity_id":"svc-to-delete","reason":"duplicate of another service"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "ed-out") || !strings.Contains(rec.Body.String(), "ed-in") {
		t.Fatalf("entity-delete while linked: status=%d, want 409 naming both edges, body=%s", rec.Code, rec.Body.String())
	}
	if rec := post("/tools/icg.entity-get", `{"id":"svc-to-delete"}`); rec.Code != http.StatusOK {
		t.Fatalf("a refused removal must leave the entity, entity-get status=%d", rec.Code)
	}

	// 5. With cascade the entity and both edges go, and the answer lists them.
	rec = post("/tools/icg.entity-delete", `{"entity_id":"svc-to-delete","reason":"duplicate of another service","cascade":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ed-out") || !strings.Contains(rec.Body.String(), "ed-in") {
		t.Fatalf("entity-delete cascade: status=%d, want 200 listing both edges, body=%s", rec.Code, rec.Body.String())
	}

	// 6. The entity is gone.
	if rec := post("/tools/icg.entity-get", `{"id":"svc-to-delete"}`); rec.Code != http.StatusNotFound {
		t.Errorf("entity-get after delete: status=%d, want 404, body=%s", rec.Code, rec.Body.String())
	}

	// 7. Both edges are gone.
	edgesFromAfter, _ := store.ListEdgesFrom(ctx, testWS, "svc-to-delete")
	edgesToAfter, _ := store.ListEdgesTo(ctx, testWS, "svc-to-delete")
	if len(edgesFromAfter) != 0 || len(edgesToAfter) != 0 {
		t.Errorf("after delete: edgesFrom=%d edgesTo=%d, want 0", len(edgesFromAfter), len(edgesToAfter))
	}

	// 8. The audit trail keeps the pre-delete snapshot and the reason, and
	// holds one deletion per removed edge.
	removedEdges := map[string]bool{}
	entityDeleted := false
	for _, e := range audit.events {
		if e.Op != icg.EventDeleted || e.Reason == "" {
			continue
		}
		if e.EdgeID != "" {
			removedEdges[e.EdgeID] = true
		}
		if e.EntityID == "svc-to-delete" {
			entityDeleted = true
			if len(e.Before) == 0 {
				t.Error("EventDeleted.Before is empty, want entity snapshot for audit")
			}
		}
	}
	if !entityDeleted || !removedEdges["ed-out"] || !removedEdges["ed-in"] {
		t.Errorf("audit trail: want the entity and both edges recorded as deleted with a reason, got entity=%v edges=%v", entityDeleted, removedEdges)
	}
}

// TestEntityDeleteNotFound verifies 404 when deleting a non-existent entity.
func TestEntityDeleteNotFound(t *testing.T) {
	h, _, _ := setupEntityDeleteHandlers(t)
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest("POST", "/tools/icg.entity-delete", strings.NewReader(`{"entity_id":"nonexistent","reason":"cleanup"}`))
	req.Header.Set("X-Ukar-Workspace", "test-ws")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status=%d, want 404 for non-existent entity", rec.Code)
	}
}
