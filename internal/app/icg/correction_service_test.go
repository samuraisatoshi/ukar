package icgapp_test

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// fakeCorrections mirrors, in memory, what PgICGCorrectionStore does in one
// transaction: each method either changes everything or nothing.
type fakeCorrections struct {
	s          *importFakeStore
	replaceErr error
}

func (c *fakeCorrections) DeleteEdge(_ context.Context, _, edgeID string) (icg.Edge, error) {
	for i, e := range c.s.edges {
		if e.ID == edgeID {
			c.s.edges = append(c.s.edges[:i:i], c.s.edges[i+1:]...)
			return e, nil
		}
	}
	return icg.Edge{}, icg.ErrEdgeNotFound
}

func (c *fakeCorrections) RemoveEntity(_ context.Context, _, id string, cascade bool) (icg.RemovalReport, error) {
	ent, ok := c.s.entities[id]
	if !ok {
		return icg.RemovalReport{}, icg.ErrEntityNotFound
	}
	var touching, rest []icg.Edge
	for _, e := range c.s.edges {
		if e.FromID == id || e.ToID == id {
			touching = append(touching, e)
		} else {
			rest = append(rest, e)
		}
	}
	sort.Slice(touching, func(i, j int) bool { return touching[i].ID < touching[j].ID })
	var kids []string
	for kid, e := range c.s.entities {
		if e.ParentID == id {
			kids = append(kids, kid)
		}
	}
	sort.Strings(kids)
	if !cascade && (len(touching) > 0 || len(kids) > 0) {
		var edgeIDs []string
		for _, e := range touching {
			edgeIDs = append(edgeIDs, e.ID)
		}
		return icg.RemovalReport{}, &icg.HasLinksError{EntityID: id, EdgeIDs: edgeIDs, ChildIDs: kids}
	}
	c.s.edges = rest
	for _, kid := range kids {
		k := c.s.entities[kid]
		k.ParentID = ""
		c.s.entities[kid] = k
	}
	delete(c.s.entities, id)
	return icg.RemovalReport{Entity: ent, Edges: touching, Children: kids}, nil
}

func (c *fakeCorrections) ReplaceEntity(_ context.Context, _, oldID string, next icg.Entity) (icg.ReplacementReport, error) {
	if c.replaceErr != nil {
		return icg.ReplacementReport{}, c.replaceErr
	}
	old, ok := c.s.entities[oldID]
	if !ok {
		return icg.ReplacementReport{}, icg.ErrEntityNotFound
	}
	if _, dup := c.s.entities[next.ID]; dup {
		return icg.ReplacementReport{}, icg.ErrDuplicateEntity
	}
	var moves []icg.EdgeMove
	for i, e := range c.s.edges {
		if e.FromID != oldID && e.ToID != oldID {
			continue
		}
		after := e
		if after.FromID == oldID {
			after.FromID = next.ID
		}
		if after.ToID == oldID {
			after.ToID = next.ID
		}
		moves = append(moves, icg.EdgeMove{Before: e, After: after})
		c.s.edges[i] = after
	}
	var kids []string
	for kid, e := range c.s.entities {
		if e.ParentID == oldID {
			e.ParentID = next.ID
			c.s.entities[kid] = e
			kids = append(kids, kid)
		}
	}
	sort.Strings(kids)
	sort.Slice(moves, func(i, j int) bool { return moves[i].Before.ID < moves[j].Before.ID })
	c.s.entities[next.ID] = next
	delete(c.s.entities, oldID)
	return icg.ReplacementReport{Old: old, New: next, Edges: moves, Children: kids}, nil
}

type correctionEnv struct {
	svc    *icgapp.Service
	store  *importFakeStore
	fake   *fakeCorrections
	events *fakeEventStore
}

// newCorrectionEnv builds a graph: api -> logs (e1), logs -> worker (e2), and
// logs-archive as a child of logs. logs is a bucket, so it can be retyped.
func newCorrectionEnv(t *testing.T) correctionEnv {
	t.Helper()
	ctx := context.Background()
	store := newImportFakeStore()
	for _, ty := range []string{"bucket", "dataset", "service"} {
		_ = store.UpsertEntityType(ctx, icg.EntityType{ID: ty})
	}
	_ = store.UpsertRelationType(ctx, icg.RelationType{ID: "uses"})
	_ = store.UpsertRelationType(ctx, icg.RelationType{ID: "stores_in", ToTypes: []string{"bucket"}})
	for _, e := range []icg.Entity{
		{ID: "prod:bucket:logs", TypeID: "bucket", Env: "prod", Name: "logs", ComplianceStatus: icg.StatusCompliant},
		{ID: "prod:service:api", TypeID: "service", Env: "prod", Name: "api"},
		{ID: "prod:service:worker", TypeID: "service", Env: "prod", Name: "worker"},
		{ID: "prod:bucket:logs-archive", TypeID: "bucket", Env: "prod", Name: "logs-archive", ParentID: "prod:bucket:logs"},
	} {
		e.WorkspaceID = testWorkspaceID
		store.entities[e.ID] = e
	}
	store.edges = []icg.Edge{
		{ID: "e1", FromID: "prod:service:api", ToID: "prod:bucket:logs", RelationType: "uses", WorkspaceID: testWorkspaceID},
		{ID: "e2", FromID: "prod:bucket:logs", ToID: "prod:service:worker", RelationType: "uses", WorkspaceID: testWorkspaceID},
	}
	events := &fakeEventStore{}
	fake := &fakeCorrections{s: store}
	svc := icgapp.NewService(store, &fakePolicyStore{})
	svc.SetEventStore(events)
	svc.SetCorrectionStore(fake)
	return correctionEnv{svc: svc, store: store, fake: fake, events: events}
}

func actorCtx() context.Context { return icgapp.ContextWithActor(context.Background(), "session-1") }

func (e correctionEnv) edgeIDs() []string {
	var ids []string
	for _, ed := range e.store.edges {
		ids = append(ids, ed.ID)
	}
	return ids
}

// ─── guard ────────────────────────────────────────────────────────────────────────────────

func TestCorrection_ReasonIsRequiredAndNothingChanges(t *testing.T) {
	env := newCorrectionEnv(t)
	for _, reason := range []string{"", "   ", strings.Repeat("x", 501)} {
		if _, err := env.svc.RemoveEntity(actorCtx(), testWorkspaceID, "prod:service:worker", reason, true); !errors.Is(err, icg.ErrReasonRequired) {
			t.Errorf("RemoveEntity reason %q: want ErrReasonRequired, got %v", reason, err)
		}
		if _, err := env.svc.UnlinkEdge(actorCtx(), testWorkspaceID, "e1", reason); !errors.Is(err, icg.ErrReasonRequired) {
			t.Errorf("UnlinkEdge reason %q: want ErrReasonRequired, got %v", reason, err)
		}
		if _, err := env.svc.RetypeEntity(actorCtx(), testWorkspaceID, "prod:bucket:logs", "dataset", "", reason); !errors.Is(err, icg.ErrReasonRequired) {
			t.Errorf("RetypeEntity reason %q: want ErrReasonRequired, got %v", reason, err)
		}
	}
	if len(env.store.entities) != 4 || len(env.store.edges) != 2 || len(env.events.events) != 0 {
		t.Errorf("a refused correction must change nothing: %d entities, %d edges, %d events", len(env.store.entities), len(env.store.edges), len(env.events.events))
	}
}

func TestCorrection_WorkspaceIsRequired(t *testing.T) {
	env := newCorrectionEnv(t)
	if _, err := env.svc.UnlinkEdge(actorCtx(), "", "e1", "why"); !errors.Is(err, icg.ErrInvalidWorkspaceID) {
		t.Errorf("want ErrInvalidWorkspaceID, got %v", err)
	}
}

func TestCorrection_FailsClosedWithoutStoreOrAuditTrail(t *testing.T) {
	store := newImportFakeStore()
	store.entities["prod:bucket:logs"] = icg.Entity{ID: "prod:bucket:logs", TypeID: "bucket"}

	noStore := icgapp.NewService(store, &fakePolicyStore{})
	noStore.SetEventStore(&fakeEventStore{})
	if _, err := noStore.RemoveEntity(actorCtx(), testWorkspaceID, "prod:bucket:logs", "why", true); !errors.Is(err, icg.ErrCorrectionUnavailable) {
		t.Errorf("no correction store: want ErrCorrectionUnavailable, got %v", err)
	}

	noAudit := icgapp.NewService(store, &fakePolicyStore{})
	noAudit.SetCorrectionStore(&fakeCorrections{s: store})
	if _, err := noAudit.RemoveEntity(actorCtx(), testWorkspaceID, "prod:bucket:logs", "why", true); !errors.Is(err, icg.ErrCorrectionUnavailable) {
		t.Errorf("no audit trail: want ErrCorrectionUnavailable, got %v", err)
	}
	if _, still := store.entities["prod:bucket:logs"]; !still {
		t.Error("a change that cannot be recorded must not be made")
	}
}

// ─── entity removal ─────────────────────────────────────────────────────────────────────

func TestRemoveEntity_RefusesWhileLinksRemainAndNamesThem(t *testing.T) {
	env := newCorrectionEnv(t)
	_, err := env.svc.RemoveEntity(actorCtx(), testWorkspaceID, "prod:bucket:logs", "duplicate of another bucket", false)
	if !errors.Is(err, icg.ErrEntityHasLinks) {
		t.Fatalf("want ErrEntityHasLinks, got %v", err)
	}
	for _, want := range []string{"e1", "e2", "prod:bucket:logs-archive", "cascade=true"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal must name %q, got: %v", want, err)
		}
	}
	if _, still := env.store.entities["prod:bucket:logs"]; !still || len(env.store.edges) != 2 || len(env.events.events) != 0 {
		t.Error("a refused removal must change nothing and record nothing")
	}
}

func TestRemoveEntity_StandaloneNeedsNoCascade(t *testing.T) {
	env := newCorrectionEnv(t)
	res, err := env.svc.RemoveEntity(actorCtx(), testWorkspaceID, "prod:bucket:logs-archive", "created by mistake", false)
	if err != nil {
		t.Fatalf("remove: %v", err)
	}
	if len(res.EdgesRemoved) != 0 || len(res.ChildrenDetached) != 0 {
		t.Errorf("nothing was attached, got %+v", res)
	}
	if _, gone := env.store.entities["prod:bucket:logs-archive"]; gone {
		t.Error("the entity must be gone")
	}
}

func TestRemoveEntity_CascadeReportsAndAuditsEveryEdgeAndChild(t *testing.T) {
	env := newCorrectionEnv(t)
	res, err := env.svc.RemoveEntity(actorCtx(), testWorkspaceID, "prod:bucket:logs", "duplicate of another bucket", true)
	if err != nil {
		t.Fatalf("remove: %v", err)
	}
	if len(res.EdgesRemoved) != 2 || res.EdgesRemoved[0].ID != "e1" || res.EdgesRemoved[1].ID != "e2" {
		t.Errorf("want edges e1,e2 reported, got %+v", res.EdgesRemoved)
	}
	if len(res.ChildrenDetached) != 1 || res.ChildrenDetached[0] != "prod:bucket:logs-archive" {
		t.Errorf("want the archive child detached, got %v", res.ChildrenDetached)
	}
	if kid := env.store.entities["prod:bucket:logs-archive"]; kid.ParentID != "" {
		t.Errorf("the child must survive without a parent, got parent %q", kid.ParentID)
	}

	if len(env.events.events) != 4 {
		t.Fatalf("want 4 events (2 edges, 1 child, 1 entity), got %d", len(env.events.events))
	}
	ops := map[string]icg.EventOp{}
	for _, ev := range env.events.events {
		if ev.Actor != "session-1" || !strings.Contains(ev.Reason, "duplicate of another bucket") {
			t.Errorf("every event records who and why, got actor %q reason %q", ev.Actor, ev.Reason)
		}
		ops[ev.EdgeID+ev.EntityID] = ev.Op
	}
	if ops["e1"] != icg.EventDeleted || ops["e2"] != icg.EventDeleted || ops["prod:bucket:logs"] != icg.EventDeleted || ops["prod:bucket:logs-archive"] != icg.EventUpdated {
		t.Errorf("unexpected event ops: %v", ops)
	}
}

func TestRemoveEntity_UnknownEntityIsNotFound(t *testing.T) {
	env := newCorrectionEnv(t)
	if _, err := env.svc.RemoveEntity(actorCtx(), testWorkspaceID, "prod:bucket:nope", "why", true); !errors.Is(err, icg.ErrEntityNotFound) {
		t.Errorf("want ErrEntityNotFound, got %v", err)
	}
}

// ─── edge removal ──────────────────────────────────────────────────────────────────────

func TestUnlinkEdge_RemovesExactlyThatEdgeAndRecordsIt(t *testing.T) {
	env := newCorrectionEnv(t)
	res, err := env.svc.UnlinkEdge(actorCtx(), testWorkspaceID, "e1", "api no longer reads logs")
	if err != nil {
		t.Fatalf("unlink: %v", err)
	}
	if res.ID != "e1" || res.FromID != "prod:service:api" || res.ToID != "prod:bucket:logs" {
		t.Errorf("unexpected result %+v", res)
	}
	if ids := env.edgeIDs(); len(ids) != 1 || ids[0] != "e2" {
		t.Errorf("only e2 may remain, got %v", ids)
	}
	if len(env.events.events) != 1 {
		t.Fatalf("want 1 event, got %d", len(env.events.events))
	}
	ev := env.events.events[0]
	if ev.Op != icg.EventDeleted || ev.EdgeID != "e1" || ev.Actor != "session-1" || ev.Reason != "api no longer reads logs" || len(ev.Before) == 0 {
		t.Errorf("the event must keep who, why and the edge as it was, got %+v", ev)
	}
}

func TestUnlinkEdge_MissingEdgeIsNotFound(t *testing.T) {
	env := newCorrectionEnv(t)
	if _, err := env.svc.UnlinkEdge(actorCtx(), testWorkspaceID, "e9", "why"); !errors.Is(err, icg.ErrEdgeNotFound) {
		t.Errorf("want ErrEdgeNotFound, got %v", err)
	}
	if len(env.events.events) != 0 || len(env.store.edges) != 2 {
		t.Error("a miss must change nothing and record nothing")
	}
}

// ─── retype ──────────────────────────────────────────────────────────────────────────

func TestRetypeEntity_ReplacesWithNewIdAndKeepsEdgesAndChildrenPointingRight(t *testing.T) {
	env := newCorrectionEnv(t)
	res, err := env.svc.RetypeEntity(actorCtx(), testWorkspaceID, "prod:bucket:logs", "dataset", "", "it is a dataset, not a bucket")
	if err != nil {
		t.Fatalf("retype: %v", err)
	}
	if res.OldID != "prod:bucket:logs" || res.NewID != "prod:dataset:logs" || res.TypeID != "dataset" {
		t.Errorf("unexpected result %+v", res)
	}
	if _, old := env.store.entities["prod:bucket:logs"]; old {
		t.Error("the old entity must be gone")
	}
	next, ok := env.store.entities["prod:dataset:logs"]
	if !ok || next.TypeID != "dataset" || next.ComplianceStatus != icg.StatusUnknown {
		t.Fatalf("want the new entity with the new type and an unknown status, got %+v ok=%v", next, ok)
	}

	// Both directions of the edges follow the entity, keeping their own ids.
	by := map[string]icg.Edge{}
	for _, e := range env.store.edges {
		by[e.ID] = e
	}
	if by["e1"].ToID != "prod:dataset:logs" || by["e1"].FromID != "prod:service:api" {
		t.Errorf("e1 (into the entity) must now point at the new id, got %+v", by["e1"])
	}
	if by["e2"].FromID != "prod:dataset:logs" || by["e2"].ToID != "prod:service:worker" {
		t.Errorf("e2 (out of the entity) must now start at the new id, got %+v", by["e2"])
	}
	if kid := env.store.entities["prod:bucket:logs-archive"]; kid.ParentID != "prod:dataset:logs" {
		t.Errorf("the child must follow its parent to the new id, got %q", kid.ParentID)
	}
	if len(res.EdgesMoved) != 2 || len(res.ChildrenMoved) != 1 {
		t.Errorf("want 2 edges and 1 child reported, got %+v", res)
	}

	// The two records point at each other, and each move is its own event.
	if len(env.events.events) != 5 {
		t.Fatalf("want 5 events (created, 2 edges, 1 child, deleted), got %d", len(env.events.events))
	}
	created, deleted := env.events.events[0], env.events.events[4]
	if created.Op != icg.EventCreated || created.EntityID != "prod:dataset:logs" || !strings.Contains(created.Reason, "prod:bucket:logs") {
		t.Errorf("the creation must point back at the old id, got %+v", created)
	}
	if deleted.Op != icg.EventDeleted || deleted.EntityID != "prod:bucket:logs" || !strings.Contains(deleted.Reason, "prod:dataset:logs") {
		t.Errorf("the deletion must point forward at the new id, got %+v", deleted)
	}
	for _, ev := range env.events.events {
		if ev.Actor != "session-1" || !strings.Contains(ev.Reason, "it is a dataset, not a bucket") {
			t.Errorf("every event records who and why, got actor %q reason %q", ev.Actor, ev.Reason)
		}
	}
}

func TestRetypeEntity_RefusesWithoutChangingAnythingWhen(t *testing.T) {
	cases := []struct {
		name    string
		id      string
		typeID  string
		newID   string
		setup   func(correctionEnv)
		wantErr error
	}{
		{name: "same type", id: "prod:bucket:logs", typeID: "bucket", wantErr: icg.ErrInvalidTypeID},
		{name: "unknown type", id: "prod:bucket:logs", typeID: "nope", wantErr: icg.ErrInvalidTypeID},
		{name: "missing type", id: "prod:bucket:logs", typeID: "", wantErr: icg.ErrInvalidTypeID},
		{name: "new id carries another type", id: "prod:bucket:logs", typeID: "dataset", newID: "prod:service:logs", wantErr: icg.ErrInvalidTypeID},
		{name: "new id equals the old one", id: "prod:bucket:logs", typeID: "dataset", newID: "prod:bucket:logs", wantErr: icg.ErrDuplicateEntity},
		{name: "derived id already taken", id: "prod:bucket:logs", typeID: "dataset", wantErr: icg.ErrDuplicateEntity,
			setup: func(e correctionEnv) {
				e.store.entities["prod:dataset:logs"] = icg.Entity{ID: "prod:dataset:logs", TypeID: "dataset"}
			}},
		{name: "id is not shaped env:type:name and no new_id", id: "qa-lb-backend", typeID: "dataset", wantErr: icg.ErrInvalidTypeID,
			setup: func(e correctionEnv) {
				e.store.entities["qa-lb-backend"] = icg.Entity{ID: "qa-lb-backend", TypeID: "bucket"}
			}},
		{name: "a relation would not allow the new type", id: "prod:bucket:logs", typeID: "dataset", wantErr: icg.ErrIncompatibleRelation,
			setup: func(e correctionEnv) {
				e.store.edges = append(e.store.edges, icg.Edge{ID: "e3", FromID: "prod:service:api", ToID: "prod:bucket:logs", RelationType: "stores_in", WorkspaceID: testWorkspaceID})
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newCorrectionEnv(t)
			if tc.setup != nil {
				tc.setup(env)
			}
			entities, edges := len(env.store.entities), len(env.store.edges)
			_, err := env.svc.RetypeEntity(actorCtx(), testWorkspaceID, tc.id, tc.typeID, tc.newID, "why")
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("want %v, got %v", tc.wantErr, err)
			}
			if len(env.store.entities) != entities || len(env.store.edges) != edges || len(env.events.events) != 0 {
				t.Error("a refused retype must change nothing and record nothing")
			}
		})
	}
}

func TestRetypeEntity_AcceptsExplicitNewIdForLegacyShapes(t *testing.T) {
	env := newCorrectionEnv(t)
	env.store.entities["qa-lb-backend"] = icg.Entity{ID: "qa-lb-backend", TypeID: "bucket", Env: "qa", Name: "lb-backend", WorkspaceID: testWorkspaceID}
	res, err := env.svc.RetypeEntity(actorCtx(), testWorkspaceID, "qa-lb-backend", "dataset", "qa:dataset:lb-backend", "wrong type")
	if err != nil {
		t.Fatalf("retype: %v", err)
	}
	if res.NewID != "qa:dataset:lb-backend" {
		t.Errorf("want the explicit id, got %q", res.NewID)
	}
}

func TestRetypeEntity_StoreFailureLeavesTheGraphAndTheTrailUntouched(t *testing.T) {
	env := newCorrectionEnv(t)
	env.fake.replaceErr = errors.New("transaction rolled back")
	if _, err := env.svc.RetypeEntity(actorCtx(), testWorkspaceID, "prod:bucket:logs", "dataset", "", "why"); err == nil {
		t.Fatal("the store failure must reach the caller")
	}
	if _, ok := env.store.entities["prod:bucket:logs"]; !ok || len(env.store.edges) != 2 || len(env.events.events) != 0 {
		t.Error("a failed replacement must leave the entity, its edges and the trail as they were")
	}
}
