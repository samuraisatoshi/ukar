package icgapp_test

import (
	"context"
	"fmt"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// fakeEventStore captures emitted audit events in memory.
type fakeEventStore struct{ events []icg.EntityEvent }

func (f *fakeEventStore) AppendEvent(_ context.Context, e icg.EntityEvent) (icg.EntityEvent, error) {
	e.ID = fmt.Sprintf("evt-%d", len(f.events)+1)
	f.events = append(f.events, e)
	return e, nil
}
func (f *fakeEventStore) ListByEntity(_ context.Context, _, _ string, _ int) ([]icg.EntityEvent, error) {
	return nil, nil
}
func (f *fakeEventStore) ListByEdge(_ context.Context, _, _ string, _ int) ([]icg.EntityEvent, error) {
	return nil, nil
}

func newInstrumentedSvc(t *testing.T) (*icgapp.Service, *importFakeStore, *fakeEventStore) {
	t.Helper()
	store := newImportFakeStore()
	// RegisterEntity/LinkEdge require the type/relation to pre-exist.
	_ = store.UpsertEntityType(context.Background(), icg.EntityType{ID: "bucket"})
	_ = store.UpsertRelationType(context.Background(), icg.RelationType{ID: "depends_on"})
	events := &fakeEventStore{}
	svc := icgapp.NewService(store, &fakePolicyStore{})
	svc.SetEventStore(events)
	return svc, store, events
}

func TestInstrumentation_RegisterEntityEmitsCreated(t *testing.T) {
	svc, _, events := newInstrumentedSvc(t)
	ctx := icgapp.ContextWithActor(context.Background(), "session-1")

	if _, err := svc.RegisterEntity(ctx, icg.Entity{ID: "prod:bucket:b1", WorkspaceID: testWorkspaceID, TypeID: "bucket", Env: "prod", Name: "b1"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if len(events.events) != 1 {
		t.Fatalf("want 1 event, got %d", len(events.events))
	}
	ev := events.events[0]
	if ev.Op != icg.EventCreated || ev.EntityID != "prod:bucket:b1" {
		t.Errorf("event = %+v", ev)
	}
	if ev.Actor != "session-1" {
		t.Errorf("actor = %q, want session-1", ev.Actor)
	}
	if len(ev.After) == 0 {
		t.Error("after snapshot must be set on created")
	}
}

func TestInstrumentation_UpdateEntityEmitsUpdatedWithBeforeAfter(t *testing.T) {
	svc, _, events := newInstrumentedSvc(t)
	ctx := icgapp.ContextWithActor(context.Background(), "session-2")
	if _, err := svc.RegisterEntity(ctx, icg.Entity{ID: "prod:bucket:b1", WorkspaceID: testWorkspaceID, TypeID: "bucket", Env: "prod", Name: "b1"}); err != nil {
		t.Fatalf("register: %v", err)
	}

	if _, err := svc.UpdateEntity(ctx, testWorkspaceID, "prod:bucket:b1", icg.Entity{Name: "b1-renamed"}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if len(events.events) != 2 {
		t.Fatalf("want 2 events, got %d", len(events.events))
	}
	upd := events.events[1]
	if upd.Op != icg.EventUpdated {
		t.Errorf("op = %s, want updated", upd.Op)
	}
	if len(upd.Before) == 0 || len(upd.After) == 0 {
		t.Errorf("updated event needs before+after: %+v", upd)
	}
}

func TestInstrumentation_LinkEdgeEmitsCreated(t *testing.T) {
	svc, _, events := newInstrumentedSvc(t)
	ctx := icgapp.ContextWithActor(context.Background(), "session-3")
	if _, err := svc.RegisterEntity(ctx, icg.Entity{ID: "a", WorkspaceID: testWorkspaceID, TypeID: "bucket", Env: "prod", Name: "a"}); err != nil {
		t.Fatalf("register a: %v", err)
	}
	if _, err := svc.RegisterEntity(ctx, icg.Entity{ID: "b", WorkspaceID: testWorkspaceID, TypeID: "bucket", Env: "prod", Name: "b"}); err != nil {
		t.Fatalf("register b: %v", err)
	}
	events.events = nil // isolate the edge event

	if _, err := svc.LinkEdge(ctx, icg.Edge{ID: "e1", WorkspaceID: testWorkspaceID, FromID: "a", ToID: "b", RelationType: "depends_on"}); err != nil {
		t.Fatalf("link: %v", err)
	}
	if len(events.events) != 1 {
		t.Fatalf("want 1 edge event, got %d", len(events.events))
	}
	ev := events.events[0]
	if ev.Op != icg.EventCreated || ev.EdgeID != "e1" || ev.EntityID != "" {
		t.Errorf("edge event = %+v", ev)
	}
}

func TestInstrumentation_NilEventStoreIsNoOp(t *testing.T) {
	store := newImportFakeStore()
	_ = store.UpsertEntityType(context.Background(), icg.EntityType{ID: "bucket"})
	svc := icgapp.NewService(store, &fakePolicyStore{}) // no SetEventStore
	if _, err := svc.RegisterEntity(context.Background(), icg.Entity{ID: "x", WorkspaceID: testWorkspaceID, TypeID: "bucket", Env: "prod", Name: "x"}); err != nil {
		t.Fatalf("register must succeed without event store: %v", err)
	}
}

func TestInstrumentation_EmptyActorWhenNoSession(t *testing.T) {
	svc, _, events := newInstrumentedSvc(t)
	if _, err := svc.RegisterEntity(context.Background(), icg.Entity{ID: "y", WorkspaceID: testWorkspaceID, TypeID: "bucket", Env: "prod", Name: "y"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if events.events[0].Actor != "" {
		t.Errorf("actor must be empty without session context, got %q", events.events[0].Actor)
	}
}
