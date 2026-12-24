package postgres

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// minimalICGStore is the smallest icg.Store fake that satisfies the full
// interface — the decorator tests only care about a handful of methods
// (UpsertEntity/UpsertEdge/GetEntity/env-workspace mapping), everything else
// is a no-op stub, same spirit as icgapp's fakeStore.
type minimalICGStore struct {
	entities     map[string]icg.Entity
	envWorkspace map[string]map[string]bool // workspaceID -> set of envs it claimed
}

func newMinimalICGStore() *minimalICGStore {
	return &minimalICGStore{entities: map[string]icg.Entity{}, envWorkspace: map[string]map[string]bool{}}
}

func (m *minimalICGStore) UpsertEntityType(context.Context, icg.EntityType) error { return nil }
func (m *minimalICGStore) GetEntityType(context.Context, string) (icg.EntityType, error) {
	return icg.EntityType{}, icg.ErrTypeNotFound
}
func (m *minimalICGStore) ListEntityTypes(context.Context) ([]icg.EntityType, error)  { return nil, nil }
func (m *minimalICGStore) UpsertRelationType(context.Context, icg.RelationType) error { return nil }
func (m *minimalICGStore) GetRelationType(context.Context, string) (icg.RelationType, error) {
	return icg.RelationType{}, icg.ErrRelationTypeNotFound
}
func (m *minimalICGStore) ListRelationTypes(context.Context) ([]icg.RelationType, error) {
	return nil, nil
}
func (m *minimalICGStore) UpsertEntity(_ context.Context, e icg.Entity) error {
	m.entities[e.ID] = e
	return nil
}
func (m *minimalICGStore) GetEntity(_ context.Context, _, id string) (icg.Entity, error) {
	e, ok := m.entities[id]
	if !ok {
		return icg.Entity{}, icg.ErrEntityNotFound
	}
	return e, nil
}
func (m *minimalICGStore) GetEntityByName(context.Context, string, string, string, string) (icg.Entity, error) {
	return icg.Entity{}, icg.ErrEntityNotFound
}
func (m *minimalICGStore) ListEntities(context.Context, string, string, string, icg.ComplianceStatus) ([]icg.Entity, error) {
	return nil, nil
}
func (m *minimalICGStore) UpdateEntityCompliance(context.Context, string, string, icg.ComplianceStatus) error {
	return nil
}
func (m *minimalICGStore) DeleteEntity(context.Context, string, string) error { return nil }
func (m *minimalICGStore) UpsertEdge(context.Context, icg.Edge) error        { return nil }
func (m *minimalICGStore) ListEdgesFrom(context.Context, string, string) ([]icg.Edge, error) {
	return nil, nil
}
func (m *minimalICGStore) ListEdgesTo(context.Context, string, string) ([]icg.Edge, error) {
	return nil, nil
}
func (m *minimalICGStore) ListEdgesByEnv(context.Context, string, string) ([]icg.Edge, error) {
	return nil, nil
}
func (m *minimalICGStore) GetGate(_ context.Context, workspaceID, env string) (icg.Gate, error) {
	return icg.Gate{WorkspaceID: workspaceID, Env: env, Status: icg.GateOpen}, nil
}
func (m *minimalICGStore) UpsertGate(context.Context, icg.Gate) error               { return nil }
func (m *minimalICGStore) ListGates(context.Context, string) ([]icg.Gate, error)    { return nil, nil }
func (m *minimalICGStore) GetSessionMarker(context.Context, string, string, string) (icg.SessionMarker, bool, error) {
	return icg.SessionMarker{}, false, nil
}
func (m *minimalICGStore) UpsertSessionMarker(context.Context, icg.SessionMarker) error { return nil }
func (m *minimalICGStore) InsertComplianceRun(context.Context, icg.ComplianceRun) error { return nil }
func (m *minimalICGStore) ListComplianceRuns(context.Context, string, string, int) ([]icg.ComplianceRun, error) {
	return nil, nil
}
func (m *minimalICGStore) UpsertAssessment(context.Context, icg.Assessment) error { return nil }
func (m *minimalICGStore) GetAssessment(context.Context, string, string) (icg.Assessment, error) {
	return icg.Assessment{}, icg.ErrAssessmentNotFound
}
func (m *minimalICGStore) ListActiveAssessments(context.Context) ([]icg.Assessment, error) {
	return nil, nil
}
func (m *minimalICGStore) UpsertTemplate(context.Context, icg.Template) error { return nil }
func (m *minimalICGStore) GetTemplate(context.Context, string) (icg.Template, error) {
	return icg.Template{}, icg.ErrTemplateNotFound
}
func (m *minimalICGStore) ListTemplates(context.Context) ([]icg.Template, error) { return nil, nil }
func (m *minimalICGStore) SetEnvWorkspace(_ context.Context, workspaceID, env string) error {
	if m.envWorkspace[workspaceID] == nil {
		m.envWorkspace[workspaceID] = map[string]bool{}
	}
	m.envWorkspace[workspaceID][env] = true
	return nil
}
func (m *minimalICGStore) GetEnvWorkspace(_ context.Context, workspaceID, env string) (bool, error) {
	return m.envWorkspace[workspaceID][env], nil
}
func (m *minimalICGStore) ListEnvWorkspaces(_ context.Context) ([]icg.EnvWorkspace, error) {
	var out []icg.EnvWorkspace
	for ws, envs := range m.envWorkspace {
		for env := range envs {
			out = append(out, icg.EnvWorkspace{Env: env, WorkspaceID: ws})
		}
	}
	return out, nil
}
func (m *minimalICGStore) RunInSnapshotTx(ctx context.Context, fn func(context.Context, icg.Store) error) error {
	return fn(ctx, m)
}

func (m *minimalICGStore) CreateExecutionPlan(context.Context, icg.ExecutionPlan) error { return nil }
func (m *minimalICGStore) GetExecutionPlan(context.Context, string, string) (icg.ExecutionPlan, error) {
	return icg.ExecutionPlan{}, icg.ErrPlanNotFound
}
func (m *minimalICGStore) SaveExecutionPlan(context.Context, icg.ExecutionPlan, int) error {
	return nil
}
func (m *minimalICGStore) ListActiveExecutionPlans(context.Context, string) ([]icg.ExecutionPlan, error) {
	return nil, nil
}
func (m *minimalICGStore) ListExecutionPlanWorkspaces(context.Context) ([]string, error) {
	return nil, nil
}

func TestSnapshotDirtyTracker_CoalescesRepeatedMarksIntoOneExport(t *testing.T) {
	store := newMinimalICGStore()
	tracker := NewSnapshotDirtyTracker(store)
	var calls []string
	tracker.SetExportFn(func(_ context.Context, _, env string) error {
		calls = append(calls, env)
		return nil
	})

	ctx := t.Context()
	tracker.MarkEnv("W1", "prod")
	tracker.MarkEnv("W1", "prod")
	tracker.MarkEnv("W1", "prod")
	tracker.ProcessPending(ctx)

	if len(calls) != 1 || calls[0] != "prod" {
		t.Errorf("calls = %v, want exactly one export of prod despite 3 marks", calls)
	}
}

func TestSnapshotDirtyTracker_MarkAllMapped(t *testing.T) {
	store := newMinimalICGStore()
	ctx := t.Context()
	_ = store.SetEnvWorkspace(ctx, "W1", "prod")
	_ = store.SetEnvWorkspace(ctx, "W1", "stg")

	tracker := NewSnapshotDirtyTracker(store)
	seen := map[string]bool{}
	tracker.SetExportFn(func(_ context.Context, _, env string) error {
		seen[env] = true
		return nil
	})

	tracker.MarkAllMapped(ctx)
	tracker.ProcessPending(ctx)

	if !seen["prod"] || !seen["stg"] {
		t.Errorf("seen = %v, want both prod and stg exported", seen)
	}
}

func TestSnapshotDirtyTracker_FailedExportStaysDirty(t *testing.T) {
	store := newMinimalICGStore()
	tracker := NewSnapshotDirtyTracker(store)
	attempts := 0
	tracker.SetExportFn(func(_ context.Context, _, env string) error {
		attempts++
		if attempts == 1 {
			return context.DeadlineExceeded // simulate a transient failure
		}
		return nil
	})

	ctx := t.Context()
	tracker.MarkEnv("W1", "prod")
	tracker.ProcessPending(ctx) // fails, env stays dirty
	tracker.ProcessPending(ctx) // retried here, succeeds

	if attempts != 2 {
		t.Errorf("attempts = %d, want 2 (initial failure + retry on next ProcessPending)", attempts)
	}
}

func TestSnapshottingStore_UpsertEntity_MarksItsOwnEnv(t *testing.T) {
	store := newMinimalICGStore()
	ctx := t.Context()
	_ = store.SetEnvWorkspace(ctx, "W1", "prod")
	tracker := NewSnapshotDirtyTracker(store)
	var exported []string
	tracker.SetExportFn(func(_ context.Context, _, env string) error {
		exported = append(exported, env)
		return nil
	})

	decorated := NewSnapshottingStore(store, tracker)
	if err := decorated.UpsertEntity(ctx, icg.Entity{ID: "e1", WorkspaceID: "W1", Env: "prod", Name: "b1"}); err != nil {
		t.Fatalf("UpsertEntity: %v", err)
	}
	tracker.ProcessPending(ctx)

	if len(exported) != 1 || exported[0] != "prod" {
		t.Errorf("exported = %v, want [prod] after UpsertEntity in env=prod", exported)
	}
	if _, err := store.GetEntity(ctx, "W1", "e1"); err != nil {
		t.Errorf("the underlying write must still happen: GetEntity(e1) = %v", err)
	}
}

func TestSnapshottingStore_UpsertEdge_MarksFromEntityEnv(t *testing.T) {
	store := newMinimalICGStore()
	ctx := t.Context()
	_ = store.SetEnvWorkspace(ctx, "W1", "prod")
	_ = store.UpsertEntity(ctx, icg.Entity{ID: "e1", WorkspaceID: "W1", Env: "prod", Name: "b1"})
	tracker := NewSnapshotDirtyTracker(store)
	var exported []string
	tracker.SetExportFn(func(_ context.Context, _, env string) error {
		exported = append(exported, env)
		return nil
	})

	decorated := NewSnapshottingStore(store, tracker)
	if err := decorated.UpsertEdge(ctx, icg.Edge{ID: "ed1", WorkspaceID: "W1", FromID: "e1", ToID: "e2", RelationType: "depends_on"}); err != nil {
		t.Fatalf("UpsertEdge: %v", err)
	}
	tracker.ProcessPending(ctx)

	if len(exported) != 1 || exported[0] != "prod" {
		t.Errorf("exported = %v, want [prod] (looked up via the edge's FromID entity)", exported)
	}
}

func TestSnapshottingStore_UpsertEntityType_MarksAllMappedEnvs(t *testing.T) {
	store := newMinimalICGStore()
	ctx := t.Context()
	_ = store.SetEnvWorkspace(ctx, "W1", "prod")
	_ = store.SetEnvWorkspace(ctx, "W1", "stg")
	tracker := NewSnapshotDirtyTracker(store)
	seen := map[string]bool{}
	tracker.SetExportFn(func(_ context.Context, _, env string) error {
		seen[env] = true
		return nil
	})

	decorated := NewSnapshottingStore(store, tracker)
	if err := decorated.UpsertEntityType(ctx, icg.EntityType{ID: "bucket", Label: "Bucket"}); err != nil {
		t.Fatalf("UpsertEntityType: %v", err)
	}
	tracker.ProcessPending(ctx)

	if !seen["prod"] || !seen["stg"] {
		t.Errorf("seen = %v, want a global-catalog mutation (EntityType) to dirty every mapped env", seen)
	}
}
