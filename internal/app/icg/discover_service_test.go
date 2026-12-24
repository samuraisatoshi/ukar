package icgapp_test

import (
	"context"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
)

func TestDiscover_ReconcilesFromLister(t *testing.T) {
	store := newImportFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})
	svc.SetResourceLister(icgapp.NewMockResourceLister("gcp", sampleResources()))

	dry, err := svc.Discover(context.Background(), testWorkspaceID, "gcp", "p1", "prod", nil, true)
	if err != nil {
		t.Fatalf("dry discover: %v", err)
	}
	if dry.Persisted || len(dry.New) != 5 {
		t.Fatalf("dry: persisted=%v new=%d", dry.Persisted, len(dry.New))
	}
	if len(store.entities) != 0 {
		t.Fatalf("dry must not persist, got %d", len(store.entities))
	}

	real, err := svc.Discover(context.Background(), testWorkspaceID, "gcp", "p1", "prod", nil, false)
	if err != nil {
		t.Fatalf("real discover: %v", err)
	}
	if !real.Persisted || len(store.entities) != 5 {
		t.Fatalf("real: persisted=%v store=%d", real.Persisted, len(store.entities))
	}
}

func TestDiscover_KindFilter(t *testing.T) {
	store := newImportFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})
	svc.SetResourceLister(icgapp.NewMockResourceLister("gcp", sampleResources()))

	res, err := svc.Discover(context.Background(), testWorkspaceID, "gcp", "p1", "prod", []string{icgapp.KindBucket}, true)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if len(res.New) != 1 {
		t.Errorf("kind filter: want 1 new, got %d", len(res.New))
	}
}

func TestDiscover_UnsupportedProvider(t *testing.T) {
	svc := icgapp.NewService(newImportFakeStore(), &fakePolicyStore{})
	if _, err := svc.Discover(context.Background(), testWorkspaceID, "azure", "p", "prod", nil, true); err == nil {
		t.Fatal("want error for unsupported provider")
	}
}

func TestDiscover_RequiresEnv(t *testing.T) {
	svc := icgapp.NewService(newImportFakeStore(), &fakePolicyStore{})
	svc.SetResourceLister(icgapp.NewMockResourceLister("gcp", nil))
	if _, err := svc.Discover(context.Background(), testWorkspaceID, "gcp", "p", "", nil, true); err == nil {
		t.Fatal("want error for empty env")
	}
}

func TestScheduleAssessment_AutoDiscoverPersisted(t *testing.T) {
	store := newAssessFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})
	a, err := svc.ScheduleAssessment(context.Background(), testWorkspaceID, "prod", 30, true)
	if err != nil {
		t.Fatalf("schedule: %v", err)
	}
	if !a.AutoDiscover {
		t.Error("AutoDiscover flag not persisted on the assessment")
	}
}
