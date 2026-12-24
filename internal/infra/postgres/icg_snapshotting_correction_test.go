package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// fakeInnerCorrection answers with canned reports, standing in for the
// Postgres correction store the decorator wraps.
type fakeInnerCorrection struct {
	edge        icg.Edge
	removal     icg.RemovalReport
	replacement icg.ReplacementReport
	err         error
}

func (f *fakeInnerCorrection) DeleteEdge(context.Context, string, string) (icg.Edge, error) {
	return f.edge, f.err
}
func (f *fakeInnerCorrection) RemoveEntity(context.Context, string, string, bool) (icg.RemovalReport, error) {
	return f.removal, f.err
}
func (f *fakeInnerCorrection) ReplaceEntity(context.Context, string, string, icg.Entity) (icg.ReplacementReport, error) {
	return f.replacement, f.err
}

// correctionDecoratorFixture wires the decorator over a reader with three entities in
// three envs and a tracker that records which (workspace, env) pairs get exported.
func correctionDecoratorFixture(inner *fakeInnerCorrection) (*SnapshottingCorrectionStore, func() map[string]bool) {
	reader := newMinimalICGStore()
	for _, e := range []icg.Entity{
		{ID: "dev:svc:a", Env: "dev"},
		{ID: "stg:svc:b", Env: "stg"},
		{ID: "prd:svc:kid", Env: "prd"},
	} {
		reader.entities[e.ID] = e
	}
	tracker := NewSnapshotDirtyTracker(reader)
	exported := map[string]bool{}
	tracker.SetExportFn(func(_ context.Context, ws, env string) error {
		exported[ws+"/"+env] = true
		return nil
	})
	decorated := NewSnapshottingCorrectionStore(inner, reader, tracker)
	return decorated, func() map[string]bool {
		tracker.ProcessPending(context.Background())
		return exported
	}
}

func assertExported(t *testing.T, got map[string]bool, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("want exports %v, got %v", want, got)
		return
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("want %s exported, got %v", w, got)
		}
	}
}

func TestSnapshottingCorrection_DeleteEdgeDirtiesTheSourceEntitysEnv(t *testing.T) {
	dec, exported := correctionDecoratorFixture(&fakeInnerCorrection{edge: icg.Edge{ID: "e1", FromID: "dev:svc:a", ToID: "stg:svc:b"}})
	if _, err := dec.DeleteEdge(context.Background(), "W", "e1"); err != nil {
		t.Fatalf("delete edge: %v", err)
	}
	// An edge belongs to its source's env, so only dev is dirty, not stg.
	assertExported(t, exported(), "W/dev")
}

func TestSnapshottingCorrection_RemoveEntityDirtiesEveryEnvItTouches(t *testing.T) {
	dec, exported := correctionDecoratorFixture(&fakeInnerCorrection{removal: icg.RemovalReport{
		Entity:   icg.Entity{ID: "dev:svc:a", Env: "dev"},
		Edges:    []icg.Edge{{ID: "e1", FromID: "stg:svc:b", ToID: "dev:svc:a"}, {ID: "e2", FromID: "dev:svc:a", ToID: "stg:svc:b"}},
		Children: []string{"prd:svc:kid"},
	}})
	if _, err := dec.RemoveEntity(context.Background(), "W", "dev:svc:a", true); err != nil {
		t.Fatalf("remove: %v", err)
	}
	// dev (the entity), stg (source of an edge that went), prd (a detached child).
	assertExported(t, exported(), "W/dev", "W/stg", "W/prd")
}

func TestSnapshottingCorrection_ReplaceEntityDirtiesTheNewEnvAndTheMovedEdgesSources(t *testing.T) {
	dec, exported := correctionDecoratorFixture(&fakeInnerCorrection{replacement: icg.ReplacementReport{
		Old:      icg.Entity{ID: "dev:svc:a", Env: "dev"},
		New:      icg.Entity{ID: "dev:dataset:a", Env: "dev"},
		Edges:    []icg.EdgeMove{{After: icg.Edge{ID: "e1", FromID: "stg:svc:b", ToID: "dev:dataset:a"}}},
		Children: []string{"prd:svc:kid"},
	}})
	if _, err := dec.ReplaceEntity(context.Background(), "W", "dev:svc:a", icg.Entity{ID: "dev:dataset:a"}); err != nil {
		t.Fatalf("replace: %v", err)
	}
	assertExported(t, exported(), "W/dev", "W/stg", "W/prd")
}

func TestSnapshottingCorrection_AFailedCorrectionDirtiesNothing(t *testing.T) {
	boom := errors.New("rolled back")
	dec, exported := correctionDecoratorFixture(&fakeInnerCorrection{err: boom})
	ctx := context.Background()
	if _, err := dec.DeleteEdge(ctx, "W", "e1"); !errors.Is(err, boom) {
		t.Errorf("DeleteEdge must pass the failure through, got %v", err)
	}
	if _, err := dec.RemoveEntity(ctx, "W", "dev:svc:a", true); !errors.Is(err, boom) {
		t.Errorf("RemoveEntity must pass the failure through, got %v", err)
	}
	if _, err := dec.ReplaceEntity(ctx, "W", "dev:svc:a", icg.Entity{}); !errors.Is(err, boom) {
		t.Errorf("ReplaceEntity must pass the failure through, got %v", err)
	}
	assertExported(t, exported())
}

func TestSnapshottingCorrection_AnUnknownSourceEntityOnlySkipsItsOwnMark(t *testing.T) {
	dec, exported := correctionDecoratorFixture(&fakeInnerCorrection{removal: icg.RemovalReport{
		Entity: icg.Entity{ID: "dev:svc:a", Env: "dev"},
		Edges:  []icg.Edge{{ID: "e1", FromID: "ghost:svc:x", ToID: "dev:svc:a"}},
	}})
	if _, err := dec.RemoveEntity(context.Background(), "W", "dev:svc:a", true); err != nil {
		t.Fatalf("a lookup miss must not fail the correction, got %v", err)
	}
	assertExported(t, exported(), "W/dev")
}
