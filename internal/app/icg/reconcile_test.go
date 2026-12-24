package icgapp_test

import (
	"context"
	"encoding/json"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

func sampleResources() []icgapp.CloudResource {
	return []icgapp.CloudResource{
		{Kind: icgapp.KindBucket, Name: "my-bucket", Region: "US", Project: "p1", Labels: map[string]string{"team": "data"}},
		{Kind: icgapp.KindServiceAccount, Name: "runner@p1.iam.gserviceaccount.com", Project: "p1"},
		{Kind: icgapp.KindService, Name: "api", Region: "us-central1", Project: "p1"},
		{Kind: icgapp.KindSecret, Name: "db-pass", Project: "p1"},
		{Kind: icgapp.KindPubSubTopic, Name: "projects/p1/topics/events", Project: "p1"},
	}
}

func TestReconcileResources_DryRunThenPersistIdempotent(t *testing.T) {
	store := newImportFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})
	res := sampleResources()

	dry, err := svc.ReconcileResources(context.Background(), testWorkspaceID, "prod", "gcp", res, true)
	if err != nil {
		t.Fatalf("dry: %v", err)
	}
	if dry.Persisted || len(dry.New) != 5 {
		t.Fatalf("dry: persisted=%v new=%d", dry.Persisted, len(dry.New))
	}
	if len(store.entities) != 0 {
		t.Fatalf("dry must not persist, got %d", len(store.entities))
	}

	first, err := svc.ReconcileResources(context.Background(), testWorkspaceID, "prod", "gcp", res, false)
	if err != nil {
		t.Fatalf("persist: %v", err)
	}
	if !first.Persisted || len(first.New) != 5 {
		t.Fatalf("persist: %+v", first)
	}
	if len(store.entities) != 5 {
		t.Fatalf("want 5 entities, got %d", len(store.entities))
	}

	second, err := svc.ReconcileResources(context.Background(), testWorkspaceID, "prod", "gcp", res, false)
	if err != nil {
		t.Fatalf("reconcile2: %v", err)
	}
	if len(second.New) != 0 || second.Unchanged != 5 {
		t.Errorf("idempotency: new=%d unchanged=%d", len(second.New), second.Unchanged)
	}
	if len(store.entities) != 5 {
		t.Errorf("re-run duplicated entities: %d", len(store.entities))
	}
}

func TestReconcileResources_MapsAllKindsWithMetadata(t *testing.T) {
	store := newImportFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})
	if _, err := svc.ReconcileResources(context.Background(), testWorkspaceID, "prod", "gcp", sampleResources(), false); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	kinds := map[string]bool{}
	var bucket icg.Entity
	for _, e := range store.entities {
		kinds[e.TypeID] = true
		if e.TypeID == icgapp.KindBucket {
			bucket = e
		}
	}
	for _, k := range []string{icgapp.KindBucket, icgapp.KindServiceAccount, icgapp.KindService, icgapp.KindSecret, icgapp.KindPubSubTopic} {
		if !kinds[k] {
			t.Errorf("missing kind %s", k)
		}
	}
	var meta map[string]any
	if err := json.Unmarshal(bucket.Metadata, &meta); err != nil {
		t.Fatalf("bucket meta unmarshal: %v", err)
	}
	if meta["region"] != "US" || meta["project"] != "p1" {
		t.Errorf("bucket meta = %v", meta)
	}
	if _, ok := meta["labels"]; !ok {
		t.Errorf("bucket labels missing: %v", meta)
	}
}

func TestReconcileResources_UpdatesOnMetadataChange(t *testing.T) {
	store := newImportFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})
	res := []icgapp.CloudResource{{Kind: icgapp.KindBucket, Name: "b", Region: "US", Project: "p1"}}
	if _, err := svc.ReconcileResources(context.Background(), testWorkspaceID, "prod", "gcp", res, false); err != nil {
		t.Fatalf("seed: %v", err)
	}

	res[0].Region = "EU"
	upd, err := svc.ReconcileResources(context.Background(), testWorkspaceID, "prod", "gcp", res, true)
	if err != nil {
		t.Fatalf("update diff: %v", err)
	}
	if len(upd.Updated) != 1 || len(upd.New) != 0 {
		t.Errorf("want 1 updated, got updated=%d new=%d", len(upd.Updated), len(upd.New))
	}
}

func TestReconcileResources_RequiresEnv(t *testing.T) {
	svc := icgapp.NewService(newImportFakeStore(), &fakePolicyStore{})
	if _, err := svc.ReconcileResources(context.Background(), testWorkspaceID, "", "gcp", nil, true); err == nil {
		t.Error("want error for empty env")
	}
}
