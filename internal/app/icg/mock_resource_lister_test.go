package icgapp_test

import (
	"context"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
)

func TestMockResourceLister_FiltersByKindAndProject(t *testing.T) {
	fixtures := []icgapp.CloudResource{
		{Kind: icgapp.KindBucket, Name: "b1", Project: "p1"},
		{Kind: icgapp.KindService, Name: "svc", Project: "p1"},
		{Kind: icgapp.KindBucket, Name: "b2", Project: "p2"},
	}
	m := icgapp.NewMockResourceLister("gcp", fixtures)
	if m.Provider() != "gcp" {
		t.Errorf("provider = %q", m.Provider())
	}

	buckets, err := m.ListResources(context.Background(), "", []string{icgapp.KindBucket})
	if err != nil {
		t.Fatalf("list buckets: %v", err)
	}
	if len(buckets) != 2 {
		t.Errorf("want 2 buckets, got %d", len(buckets))
	}

	p1, _ := m.ListResources(context.Background(), "p1", nil)
	if len(p1) != 2 {
		t.Errorf("want 2 resources in p1, got %d", len(p1))
	}

	p2b, _ := m.ListResources(context.Background(), "p2", []string{icgapp.KindBucket})
	if len(p2b) != 1 || p2b[0].Name != "b2" {
		t.Errorf("combined filter = %+v", p2b)
	}
}

func TestMockResourceLister_DefaultProvider(t *testing.T) {
	if p := icgapp.NewMockResourceLister("", nil).Provider(); p != "mock" {
		t.Errorf("default provider = %q, want mock", p)
	}
}
