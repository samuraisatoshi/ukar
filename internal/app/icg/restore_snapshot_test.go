package icgapp_test

import (
	"context"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// restoreFakeStore fills in the real EntityType/RelationType/Template
// persistence the shared fakeStore stubs out (it always 404s on Get*, since
// none of the other tests in this package need round-trip fidelity there) —
// RestoreSnapshot genuinely depends on it: RegisterEntity rejects an entity
// whose type_id doesn't resolve via GetEntityType. Same embedding pattern as
// templateFakeStore (codegen_test.go) and assessFakeStore (assessment_service_test.go).
type restoreFakeStore struct {
	*fakeStore
	types     map[string]icg.EntityType
	relations map[string]icg.RelationType
	templates map[string]icg.Template
}

func newRestoreFakeStore() *restoreFakeStore {
	return &restoreFakeStore{
		fakeStore: newFakeStore(),
		types:     map[string]icg.EntityType{},
		relations: map[string]icg.RelationType{},
		templates: map[string]icg.Template{},
	}
}

func (s *restoreFakeStore) UpsertEntityType(_ context.Context, t icg.EntityType) error {
	s.types[t.ID] = t
	return nil
}
func (s *restoreFakeStore) GetEntityType(_ context.Context, id string) (icg.EntityType, error) {
	t, ok := s.types[id]
	if !ok {
		return icg.EntityType{}, icg.ErrTypeNotFound
	}
	return t, nil
}
func (s *restoreFakeStore) UpsertRelationType(_ context.Context, t icg.RelationType) error {
	s.relations[t.ID] = t
	return nil
}
func (s *restoreFakeStore) GetRelationType(_ context.Context, id string) (icg.RelationType, error) {
	t, ok := s.relations[id]
	if !ok {
		return icg.RelationType{}, icg.ErrRelationTypeNotFound
	}
	return t, nil
}
func (s *restoreFakeStore) UpsertTemplate(_ context.Context, t icg.Template) error {
	s.templates[t.EntityType] = t
	return nil
}
func (s *restoreFakeStore) GetTemplate(_ context.Context, entityType string) (icg.Template, error) {
	t, ok := s.templates[entityType]
	if !ok {
		return icg.Template{}, icg.ErrTemplateNotFound
	}
	return t, nil
}

func testSnapshot() icg.Snapshot {
	return icg.Snapshot{
		Env:           "prod",
		WorkspaceID:   "W1",
		GeneratedAt:   "2026-08-12T00:00:00Z",
		EntityTypes:   []icg.EntityType{{ID: "bucket", Label: "Bucket"}},
		RelationTypes: []icg.RelationType{{ID: "depends_on", Label: "Depends On"}},
		Policies:      []icg.Policy{{ID: "p1", Domain: icg.DomainStorage, Severity: icg.SeverityWarning, Active: true}},
		Templates:     []icg.Template{{EntityType: "bucket", TemplateBody: "resource {}"}},
		Entities: []icg.Entity{
			{ID: "e1", TypeID: "bucket", Env: "prod", Name: "b1"},
			{ID: "e2", TypeID: "bucket", Env: "prod", Name: "b2"},
		},
		Edges: []icg.Edge{{ID: "ed1", FromID: "e1", ToID: "e2", RelationType: "depends_on"}},
	}
}

func TestService_RestoreSnapshot_DryRunAppliesNothing(t *testing.T) {
	store := newFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})
	ctx := t.Context()

	result, err := svc.RestoreSnapshot(ctx, testSnapshot(), true)
	if err != nil {
		t.Fatalf("RestoreSnapshot dry_run: %v", err)
	}
	if !result.DryRun || result.Entities.Persisted {
		t.Errorf("result = %+v, want DryRun=true and Entities.Persisted=false", result)
	}
	if len(result.Entities.New) != 2 {
		t.Errorf("result.Entities.New = %+v, want 2 brand-new entities", result.Entities.New)
	}
	if _, err := store.GetEntity(ctx, testWorkspaceID, "e1"); err == nil {
		t.Error("dry_run must not have written entity e1")
	}
}

func TestService_RestoreSnapshot_AppliesInDependencyOrder(t *testing.T) {
	store := newRestoreFakeStore()
	policyStore := &fakePolicyStore{}
	svc := icgapp.NewService(store, policyStore)
	ctx := t.Context()

	result, err := svc.RestoreSnapshot(ctx, testSnapshot(), false)
	if err != nil {
		t.Fatalf("RestoreSnapshot: %v", err)
	}
	if !result.Entities.Persisted {
		t.Error("result.Entities.Persisted = false, want true after a real restore")
	}

	if _, err := store.GetEntityType(ctx, "bucket"); err != nil {
		t.Errorf("GetEntityType(bucket) after restore: %v", err)
	}
	if _, err := store.GetRelationType(ctx, "depends_on"); err != nil {
		t.Errorf("GetRelationType(depends_on) after restore: %v", err)
	}
	if _, err := store.GetEntity(ctx, testWorkspaceID, "e1"); err != nil {
		t.Errorf("GetEntity(e1) after restore: %v", err)
	}
	edges, err := store.ListEdgesFrom(ctx, testWorkspaceID, "e1")
	if err != nil || len(edges) != 1 || edges[0].ID != "ed1" {
		t.Errorf("ListEdgesFrom(e1) = %+v, %v, want [ed1]", edges, err)
	}
	if _, err := policyStore.GetPolicy(ctx, "p1"); err != nil {
		t.Errorf("GetPolicy(p1) after restore: %v", err)
	}
	if _, err := store.GetTemplate(ctx, "bucket"); err != nil {
		t.Errorf("GetTemplate(bucket) after restore: %v", err)
	}
}

func TestService_RestoreSnapshot_IsIdempotent(t *testing.T) {
	store := newRestoreFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})
	ctx := t.Context()
	snap := testSnapshot()

	if _, err := svc.RestoreSnapshot(ctx, snap, false); err != nil {
		t.Fatalf("first RestoreSnapshot: %v", err)
	}
	// A second restore of the exact same snapshot must not fail — in
	// particular AddPolicy's ErrDuplicatePolicy must be absorbed, not
	// propagated, since re-running a restore is a normal, expected operation.
	if _, err := svc.RestoreSnapshot(ctx, snap, false); err != nil {
		t.Fatalf("second RestoreSnapshot (must be idempotent): %v", err)
	}
}
