package icgapp_test

import (
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

func TestSnapshotService_Export_FailsWithoutWorkspaceMapping(t *testing.T) {
	store := newFakeStore()
	svc := icgapp.NewSnapshotService(store, &fakePolicyStore{})

	_, err := svc.Export(t.Context(), testWorkspaceID, "prod")
	if err == nil {
		t.Fatal("Export without a workspace mapping = nil error, want an error")
	}
}

func TestSnapshotService_Export_GathersFullEnvState(t *testing.T) {
	store := newFakeStore()
	ctx := t.Context()
	if err := store.SetEnvWorkspace(ctx, "W1", "prod"); err != nil {
		t.Fatalf("SetEnvWorkspace: %v", err)
	}
	store.addEntity(icg.Entity{ID: "e1", TypeID: "bucket", Env: "prod", Name: "b1"})
	store.addEntity(icg.Entity{ID: "e2", TypeID: "bucket", Env: "prod", Name: "b2"})
	store.addEntity(icg.Entity{ID: "e3", TypeID: "bucket", Env: "stg", Name: "b3"}) // different env, must not leak in
	store.addEdge(icg.Edge{ID: "ed1", FromID: "e1", ToID: "e2", RelationType: "depends_on"})

	policyStore := &fakePolicyStore{}
	if err := policyStore.AddPolicy(ctx, icg.Policy{ID: "p1", Domain: icg.DomainStorage, Severity: icg.SeverityWarning, Active: true}); err != nil {
		t.Fatalf("AddPolicy: %v", err)
	}

	svc := icgapp.NewSnapshotService(store, policyStore)
	snap, err := svc.Export(ctx, "W1", "prod")
	if err != nil {
		t.Fatalf("Export: %v", err)
	}

	if snap.Env != "prod" || snap.WorkspaceID != "W1" {
		t.Errorf("snap.Env/WorkspaceID = %q/%q, want prod/W1", snap.Env, snap.WorkspaceID)
	}
	if snap.GeneratedAt == "" {
		t.Error("snap.GeneratedAt is empty, want an RFC3339 timestamp")
	}
	if len(snap.Entities) != 2 {
		t.Errorf("len(snap.Entities) = %d, want 2 (env-scoped, stg entity must not leak in)", len(snap.Entities))
	}
	for _, e := range snap.Entities {
		if e.Env != "prod" {
			t.Errorf("snap.Entities contains entity from env %q, want only prod", e.Env)
		}
	}
	if len(snap.Edges) != 1 || snap.Edges[0].ID != "ed1" {
		t.Errorf("snap.Edges = %+v, want [ed1]", snap.Edges)
	}
	if len(snap.Policies) != 1 || snap.Policies[0].ID != "p1" {
		t.Errorf("snap.Policies = %+v, want [p1] (global catalog, duplicated into every env's snapshot)", snap.Policies)
	}
	if len(snap.Gates) != 1 || snap.Gates[0].Env != "prod" {
		t.Errorf("snap.Gates = %+v, want [{Env: prod, ...}] (always present, even with default status)", snap.Gates)
	}
}

func TestSnapshotService_Export_OmitsAssessmentWhenNoneScheduled(t *testing.T) {
	store := newFakeStore()
	ctx := t.Context()
	if err := store.SetEnvWorkspace(ctx, "W1", "prod"); err != nil {
		t.Fatalf("SetEnvWorkspace: %v", err)
	}
	svc := icgapp.NewSnapshotService(store, &fakePolicyStore{})

	snap, err := svc.Export(ctx, "W1", "prod")
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if len(snap.Assessments) != 0 {
		t.Errorf("snap.Assessments = %+v, want empty when no assessment was ever scheduled for this env", snap.Assessments)
	}
}
