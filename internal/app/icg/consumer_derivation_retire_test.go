package icgapp_test

// CD-DEPLOY-MANIFEST-RETIRE: the derivation makes an entity for each manifest that exists, so a
// retired manifest (deleted, then its entity removed) does not come back at the next derivation.

import (
	"context"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
)

const (
	retiredSvcID = "dev:service:old-api"
	keptSvcID    = "dev:service:keep-api"
)

func bothServices() fakeConsumption {
	return fakeConsumption{items: []icgapp.ServiceConsumption{
		{Service: "old-api", SecretRefs: []string{"db-password:latest"}},
		{Service: "keep-api", SecretRefs: []string{"db-password:latest"}},
	}}
}

func onlyKeptService() fakeConsumption {
	return fakeConsumption{items: []icgapp.ServiceConsumption{
		{Service: "keep-api", SecretRefs: []string{"db-password:latest"}},
	}}
}

// removeServiceEntity does what a retire does in the graph: the entity and its edges go.
func removeServiceEntity(store *derivStore, id string) {
	delete(store.entities, id)
	kept := store.edges[:0]
	for _, e := range store.edges {
		if e.FromID != id && e.ToID != id {
			kept = append(kept, e)
		}
	}
	store.edges = kept
}

func TestDerive_ARetiredServiceIsNotMadeAgain(t *testing.T) {
	ctx := context.Background()
	store := newDerivStore()
	if _, err := newDerivation(store, bothServices()).Derive(ctx, testWorkspaceID, "dev"); err != nil {
		t.Fatalf("first derivation: %v", err)
	}
	for _, id := range []string{retiredSvcID, keptSvcID} {
		if _, ok := store.entities[id]; !ok {
			t.Fatalf("the first derivation made no entity %s: %v", id, keysOf(store))
		}
	}

	// The retire: the manifest is deleted, so the source no longer lists the service; the entity goes.
	removeServiceEntity(store, retiredSvcID)
	for run := 1; run <= 2; run++ {
		if _, err := newDerivation(store, onlyKeptService()).Derive(ctx, testWorkspaceID, "dev"); err != nil {
			t.Fatalf("derivation after the retire, run %d: %v", run, err)
		}
		if _, ok := store.entities[retiredSvcID]; ok {
			t.Fatalf("run %d: the retired service came back: %v", run, keysOf(store))
		}
		if _, ok := store.entities[keptSvcID]; !ok {
			t.Fatalf("run %d: the derivation lost a service that was not retired: %v", run, keysOf(store))
		}
	}
}

// The control: this is the fault that the retire removes. A manifest that still exists makes the
// entity again, even after a person removed it.
func TestDerive_AManifestThatStillExistsMakesTheEntityAgain(t *testing.T) {
	ctx := context.Background()
	store := newDerivStore()
	if _, err := newDerivation(store, bothServices()).Derive(ctx, testWorkspaceID, "dev"); err != nil {
		t.Fatalf("first derivation: %v", err)
	}
	removeServiceEntity(store, retiredSvcID)
	if _, err := newDerivation(store, bothServices()).Derive(ctx, testWorkspaceID, "dev"); err != nil {
		t.Fatalf("second derivation: %v", err)
	}
	if _, ok := store.entities[retiredSvcID]; !ok {
		t.Fatal("the control failed: a manifest that exists must make its entity again")
	}
}
