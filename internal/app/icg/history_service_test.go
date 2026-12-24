package icgapp_test

import (
	"context"
	"testing"
	"time"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// historyEventStore is a read-capable fake with entity/edge filtering.
type historyEventStore struct{ events []icg.EntityEvent }

func (h *historyEventStore) AppendEvent(_ context.Context, e icg.EntityEvent) (icg.EntityEvent, error) {
	h.events = append(h.events, e)
	return e, nil
}
func (h *historyEventStore) ListByEntity(_ context.Context, workspaceID, entityID string, limit int) ([]icg.EntityEvent, error) {
	return h.filter(func(e icg.EntityEvent) bool { return e.WorkspaceID == workspaceID && e.EntityID == entityID }, limit), nil
}
func (h *historyEventStore) ListByEdge(_ context.Context, workspaceID, edgeID string, limit int) ([]icg.EntityEvent, error) {
	return h.filter(func(e icg.EntityEvent) bool { return e.WorkspaceID == workspaceID && e.EdgeID == edgeID }, limit), nil
}
func (h *historyEventStore) filter(match func(icg.EntityEvent) bool, limit int) []icg.EntityEvent {
	var out []icg.EntityEvent
	for _, e := range h.events { // seeded newest-first
		if match(e) {
			out = append(out, e)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func seededHistorySvc() (*icgapp.Service, time.Time) {
	t3 := time.Date(2026, 7, 11, 12, 0, 0, 0, time.UTC)
	t2 := t3.Add(-time.Hour)
	t1 := t3.Add(-2 * time.Hour)
	store := &historyEventStore{events: []icg.EntityEvent{
		{ID: "e3", EntityID: "ent-1", WorkspaceID: testWorkspaceID, Op: icg.EventUpdated, OccurredAt: t3},
		{ID: "e2", EntityID: "ent-1", WorkspaceID: testWorkspaceID, Op: icg.EventUpdated, OccurredAt: t2},
		{ID: "e1", EntityID: "ent-1", WorkspaceID: testWorkspaceID, Op: icg.EventCreated, OccurredAt: t1},
		{ID: "g1", EdgeID: "edge-1", WorkspaceID: testWorkspaceID, Op: icg.EventCreated, OccurredAt: t2},
	}}
	svc := icgapp.NewService(newImportFakeStore(), &fakePolicyStore{})
	svc.SetEventStore(store)
	return svc, t2
}

func TestEntityHistory_NewestFirst(t *testing.T) {
	svc, _ := seededHistorySvc()
	events, err := svc.EntityHistory(context.Background(), testWorkspaceID, "ent-1", 0, time.Time{})
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(events) != 3 {
		t.Fatalf("want 3 events, got %d", len(events))
	}
	if events[0].ID != "e3" {
		t.Errorf("newest-first broken: %s", events[0].ID)
	}
}

func TestEntityHistory_SinceFilter(t *testing.T) {
	svc, t2 := seededHistorySvc()
	events, err := svc.EntityHistory(context.Background(), testWorkspaceID, "ent-1", 0, t2)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(events) != 2 {
		t.Errorf("since=t2 must keep e3+e2, got %d", len(events))
	}
}

func TestEntityHistory_LimitRespected(t *testing.T) {
	svc, _ := seededHistorySvc()
	events, _ := svc.EntityHistory(context.Background(), testWorkspaceID, "ent-1", 1, time.Time{})
	if len(events) != 1 || events[0].ID != "e3" {
		t.Errorf("limit=1 must return newest only, got %+v", events)
	}
}

func TestEdgeHistory(t *testing.T) {
	svc, _ := seededHistorySvc()
	events, err := svc.EdgeHistory(context.Background(), testWorkspaceID, "edge-1", 0, time.Time{})
	if err != nil {
		t.Fatalf("edge history: %v", err)
	}
	if len(events) != 1 || events[0].EdgeID != "edge-1" {
		t.Errorf("edge history = %+v", events)
	}
}

func TestHistory_NilEventStoreEmpty(t *testing.T) {
	svc := icgapp.NewService(newImportFakeStore(), &fakePolicyStore{}) // no SetEventStore
	events, err := svc.EntityHistory(context.Background(), testWorkspaceID, "ent-1", 0, time.Time{})
	if err != nil {
		t.Fatalf("nil store must not error: %v", err)
	}
	if len(events) != 0 {
		t.Errorf("nil store must yield empty, got %d", len(events))
	}
}
