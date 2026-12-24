package icgapp_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// importFakeStore persists entity types so RegisterEntity's type validation
// succeeds after ImportFromState auto-registers discovered types.
type importFakeStore struct {
	*fakeStore
	types     map[string]icg.EntityType
	relations map[string]icg.RelationType
}

func newImportFakeStore() *importFakeStore {
	return &importFakeStore{
		fakeStore: newFakeStore(),
		types:     map[string]icg.EntityType{},
		relations: map[string]icg.RelationType{},
	}
}

func (f *importFakeStore) UpsertEntityType(_ context.Context, t icg.EntityType) error {
	f.types[t.ID] = t
	return nil
}

func (f *importFakeStore) GetEntityType(_ context.Context, id string) (icg.EntityType, error) {
	if t, ok := f.types[id]; ok {
		return t, nil
	}
	return icg.EntityType{}, icg.ErrTypeNotFound
}

func (f *importFakeStore) UpsertRelationType(_ context.Context, t icg.RelationType) error {
	f.relations[t.ID] = t
	return nil
}

func (f *importFakeStore) GetRelationType(_ context.Context, id string) (icg.RelationType, error) {
	if t, ok := f.relations[id]; ok {
		return t, nil
	}
	return icg.RelationType{}, icg.ErrRelationTypeNotFound
}

func writeFixture(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return p
}

func TestImportFromState_DryRunDoesNotPersist(t *testing.T) {
	store := newImportFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})
	path := writeFixture(t, "state.tfstate", tfStateFixture)

	res, err := svc.ImportFromState(context.Background(), testWorkspaceID, "terraform", path, "prod", true)
	if err != nil {
		t.Fatalf("ImportFromState: %v", err)
	}
	if res.Persisted {
		t.Error("dry_run must not persist")
	}
	if len(res.New) != 4 {
		t.Errorf("want 4 new, got %d", len(res.New))
	}
	if len(store.entities) != 0 {
		t.Errorf("store must be untouched in dry_run, has %d entities", len(store.entities))
	}
}

func TestImportFromState_PersistsAndIsIdempotent(t *testing.T) {
	store := newImportFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})
	path := writeFixture(t, "state.tfstate", tfStateFixture)

	first, err := svc.ImportFromState(context.Background(), testWorkspaceID, "terraform", path, "prod", false)
	if err != nil {
		t.Fatalf("first import: %v", err)
	}
	if !first.Persisted || len(first.New) != 4 {
		t.Fatalf("first import: persisted=%v new=%d", first.Persisted, len(first.New))
	}
	if len(store.entities) != 4 {
		t.Fatalf("want 4 persisted entities, got %d", len(store.entities))
	}

	// Re-import the same source: everything must be unchanged, nothing new.
	second, err := svc.ImportFromState(context.Background(), testWorkspaceID, "terraform", path, "prod", false)
	if err != nil {
		t.Fatalf("second import: %v", err)
	}
	if len(second.New) != 0 || second.Unchanged != 4 {
		t.Errorf("idempotency broken: new=%d unchanged=%d", len(second.New), second.Unchanged)
	}
	if len(store.entities) != 4 {
		t.Errorf("re-import must not duplicate, got %d entities", len(store.entities))
	}
}

func TestImportFromState_DetectsUpdated(t *testing.T) {
	store := newImportFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})

	// Seed one entity with the deterministic ID a bucket named "my-assets-bucket"
	// resolves to, but with divergent metadata.
	cai := `{"name":"//storage.googleapis.com/my-assets-bucket","asset_type":"storage.googleapis.com/Bucket","resource":{"data":{"name":"my-assets-bucket","location":"EU"}}}` + "\n"
	path := writeFixture(t, "assets.ndjson", cai)

	// First import to learn the assigned ID, then mutate stored metadata.
	if _, err := svc.ImportFromState(context.Background(), testWorkspaceID, "cai", path, "prod", false); err != nil {
		t.Fatalf("seed import: %v", err)
	}
	for id, e := range store.entities {
		e.Metadata = json.RawMessage(`{"location":"US"}`)
		store.entities[id] = e
	}

	res, err := svc.ImportFromState(context.Background(), testWorkspaceID, "cai", path, "prod", true)
	if err != nil {
		t.Fatalf("diff import: %v", err)
	}
	if len(res.Updated) != 1 || len(res.New) != 0 {
		t.Errorf("want 1 updated 0 new, got updated=%d new=%d", len(res.Updated), len(res.New))
	}
}

func TestImportFromState_UnknownSource(t *testing.T) {
	svc := icgapp.NewService(newImportFakeStore(), &fakePolicyStore{})
	path := writeFixture(t, "x.json", "{}")
	if _, err := svc.ImportFromState(context.Background(), testWorkspaceID, "pulumi", path, "prod", true); err == nil {
		t.Fatal("expected error for unknown source")
	}
}

func TestImportFromState_RequiresEnvAndPath(t *testing.T) {
	svc := icgapp.NewService(newImportFakeStore(), &fakePolicyStore{})
	if _, err := svc.ImportFromState(context.Background(), testWorkspaceID, "terraform", "/x", "", true); err == nil {
		t.Error("expected error for empty env")
	}
	if _, err := svc.ImportFromState(context.Background(), testWorkspaceID, "terraform", "", "prod", true); err == nil {
		t.Error("expected error for empty path")
	}
}
