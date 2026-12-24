package main

// CD-DEPLOY-DERIVE-STATIC-SITE: the graph side of the retire for a static site. A static site has the entity of
// type firebase_hosting_site, and it may also have the legacy service entity that an old derivation made.

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

const (
	siteEntity   = "dev:firebase_hosting_site:client-portal"
	legacyEntity = "dev:service:client-portal"
)

// siteGraph holds the entities that the test names, with the edges: s1 and shared on the site, l1 and shared on the legacy entity.
func siteGraph(ids ...string) *memGraph {
	mem := &memGraph{entities: map[string]icg.Entity{}, from: map[string][]icg.Edge{}, to: map[string][]icg.Edge{}}
	for _, id := range ids {
		mem.entities["WS-1|"+id] = icg.Entity{ID: id}
	}
	mem.from[siteEntity] = []icg.Edge{{ID: "s1"}, {ID: "shared"}}
	mem.from[legacyEntity] = []icg.Edge{{ID: "l1"}}
	mem.to[legacyEntity] = []icg.Edge{{ID: "shared"}}
	return mem
}

func previewSite(t *testing.T, mem *memGraph, workload deploy.WorkloadType) depapp.EntityPreview {
	t.Helper()
	got, err := graphWith(mem, &fakeRemover{}).PreviewServiceEntity(context.Background(), "WS-1", deploy.EnvDev, "client-portal", workload)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return got
}

func TestServiceEntityGraph_PreviewOfAStaticSiteListsBothEntities(t *testing.T) {
	mem := siteGraph(siteEntity, legacyEntity)
	got := previewSite(t, mem, deploy.WorkloadStaticSite)
	want := depapp.EntityPreview{
		EntityID: siteEntity, Exists: true, EntityIDs: []string{siteEntity, legacyEntity}, EdgeIDs: []string{"l1", "s1", "shared"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("preview = %+v, want %+v", got, want)
	}
	wantCalls := []string{
		"get WS-1 " + siteEntity, "get WS-1 " + legacyEntity,
		"from WS-1 " + siteEntity, "to WS-1 " + siteEntity, "from WS-1 " + legacyEntity, "to WS-1 " + legacyEntity,
	}
	if !reflect.DeepEqual(mem.calls, wantCalls) {
		t.Fatalf("reads = %v, want %v", mem.calls, wantCalls)
	}
}

func TestServiceEntityGraph_PreviewOfAStaticSiteWithOnlyTheLegacyEntityFindsIt(t *testing.T) {
	got := previewSite(t, siteGraph(legacyEntity), deploy.WorkloadStaticSite)
	want := depapp.EntityPreview{EntityID: legacyEntity, Exists: true, EntityIDs: []string{legacyEntity}, EdgeIDs: []string{"l1", "shared"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("preview = %+v, want %+v", got, want)
	}
}

func TestServiceEntityGraph_PreviewOfAStaticSiteWithOnlyTheNewEntity(t *testing.T) {
	got := previewSite(t, siteGraph(siteEntity), deploy.WorkloadStaticSite)
	want := depapp.EntityPreview{EntityID: siteEntity, Exists: true, EntityIDs: []string{siteEntity}, EdgeIDs: []string{"s1", "shared"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("preview = %+v, want %+v", got, want)
	}
}

func TestServiceEntityGraph_PreviewOfAStaticSiteWithNoEntityGivesTheNewId(t *testing.T) {
	got := previewSite(t, siteGraph(), deploy.WorkloadStaticSite)
	if want := (depapp.EntityPreview{EntityID: siteEntity}); !reflect.DeepEqual(got, want) {
		t.Fatalf("preview = %+v, want %+v", got, want)
	}
}

// Only a static site looks for the hosting site entity: a service of another workload that has the same name keeps its own.
func TestServiceEntityGraph_AServiceOfAnotherWorkloadLooksForTheServiceEntityOnly(t *testing.T) {
	for _, workload := range []deploy.WorkloadType{"", deploy.WorkloadCloudRun, deploy.WorkloadGoBinary} {
		mem := siteGraph(siteEntity, legacyEntity)
		got := previewSite(t, mem, workload)
		if !reflect.DeepEqual(got.EntityIDs, []string{legacyEntity}) {
			t.Errorf("workload %q: entities = %v, want the service entity only", workload, got.EntityIDs)
		}
		for _, call := range mem.calls {
			if strings.Contains(call, siteEntity) {
				t.Errorf("workload %q: the hosting site entity was read: %v", workload, mem.calls)
			}
		}
	}
}

func removeSite(rm *fakeRemover, workload deploy.WorkloadType) (depapp.EntityRemoval, error) {
	return graphWith(newMemGraph(), rm).RemoveServiceEntity(context.Background(), "WS-1", deploy.EnvDev, "client-portal", workload, "stale", "sess-1")
}

func TestServiceEntityGraph_RemoveOfAStaticSiteRemovesBothEntitiesWithTheActor(t *testing.T) {
	rm := &fakeRemover{byID: map[string]icgapp.RemovalResult{
		siteEntity:   {EntityID: siteEntity, EdgesRemoved: []icgapp.EdgeRef{{ID: "s1"}, {ID: "shared"}}},
		legacyEntity: {EntityID: legacyEntity, EdgesRemoved: []icgapp.EdgeRef{{ID: "shared"}, {ID: "l1"}}},
	}}
	got, err := removeSite(rm, deploy.WorkloadStaticSite)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := depapp.EntityRemoval{EntityID: siteEntity, Removed: true, EntityIDs: []string{siteEntity, legacyEntity}, EdgeIDs: []string{"l1", "s1", "shared"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("removal = %+v, want %+v", got, want)
	}
	wantCalls := []removeCall{
		{workspace: "WS-1", id: siteEntity, reason: "stale", actor: "sess-1", cascade: true},
		{workspace: "WS-1", id: legacyEntity, reason: "stale", actor: "sess-1", cascade: true},
	}
	if !reflect.DeepEqual(rm.calls, wantCalls) {
		t.Fatalf("calls = %+v, want %+v", rm.calls, wantCalls)
	}
}

func TestServiceEntityGraph_RemoveOfAStaticSiteWithOnlyTheLegacyEntity(t *testing.T) {
	rm := &fakeRemover{
		errByID: map[string]error{siteEntity: icg.ErrEntityNotFound},
		byID:    map[string]icgapp.RemovalResult{legacyEntity: {EntityID: legacyEntity, EdgesRemoved: []icgapp.EdgeRef{{ID: "l1"}}}},
	}
	got, err := removeSite(rm, deploy.WorkloadStaticSite)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := depapp.EntityRemoval{EntityID: legacyEntity, Removed: true, EntityIDs: []string{legacyEntity}, EdgeIDs: []string{"l1"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("removal = %+v, want %+v", got, want)
	}
	if len(rm.calls) != 2 {
		t.Fatalf("the call must try both ids, calls = %+v", rm.calls)
	}
}

func TestServiceEntityGraph_RemoveOfAStaticSiteWithNoEntityIsNotAnError(t *testing.T) {
	rm := &fakeRemover{err: icg.ErrEntityNotFound}
	got, err := removeSite(rm, deploy.WorkloadStaticSite)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := (depapp.EntityRemoval{EntityID: siteEntity}); !reflect.DeepEqual(got, want) {
		t.Fatalf("removal = %+v, want %+v", got, want)
	}
}

func TestServiceEntityGraph_AServiceOfAnotherWorkloadRemovesTheServiceEntityOnly(t *testing.T) {
	rm := &fakeRemover{res: icgapp.RemovalResult{EntityID: legacyEntity}}
	got, err := removeSite(rm, deploy.WorkloadCloudRun)
	if err != nil || !reflect.DeepEqual(got.EntityIDs, []string{legacyEntity}) {
		t.Fatalf("removal = %+v (%v), want the service entity only", got, err)
	}
	if len(rm.calls) != 1 || rm.calls[0].id != legacyEntity {
		t.Fatalf("calls = %+v, want one call for %s", rm.calls, legacyEntity)
	}
}

func TestServiceEntityGraph_AFailedRemovalOfAStaticSiteNamesTheEntityAndStopsThere(t *testing.T) {
	cause := errors.New("constraint violation")
	t.Run("the first entity fails: the second is not tried", func(t *testing.T) {
		rm := &fakeRemover{errByID: map[string]error{siteEntity: cause}}
		_, err := removeSite(rm, deploy.WorkloadStaticSite)
		if !errors.Is(err, cause) || !strings.Contains(err.Error(), siteEntity) || len(rm.calls) != 1 {
			t.Fatalf("err = %v, calls = %+v", err, rm.calls)
		}
	})
	t.Run("the second entity fails: the error names it", func(t *testing.T) {
		rm := &fakeRemover{
			byID:    map[string]icgapp.RemovalResult{siteEntity: {EntityID: siteEntity}},
			errByID: map[string]error{legacyEntity: cause},
		}
		_, err := removeSite(rm, deploy.WorkloadStaticSite)
		if !errors.Is(err, cause) || !strings.Contains(err.Error(), legacyEntity) || len(rm.calls) != 2 {
			t.Fatalf("err = %v, calls = %+v", err, rm.calls)
		}
	})
}

// The whole chain for a static site that has both entities: the service, the graph adapter and the audit adapter.
func TestRetire_AStaticSiteWithBothEntitiesLosesBothAndLeavesTheDerivation(t *testing.T) {
	repo := &memManifests{items: map[string]deploy.Manifest{}}
	_ = repo.SaveManifest(context.Background(), deploy.Manifest{Service: "client-portal", Env: deploy.EnvDev, WorkloadType: deploy.WorkloadStaticSite})
	_ = repo.SaveManifest(context.Background(), deploy.Manifest{Service: "core-api", Env: deploy.EnvDev})
	rm := &fakeRemover{byID: map[string]icgapp.RemovalResult{
		siteEntity:   {EntityID: siteEntity, EdgesRemoved: []icgapp.EdgeRef{{ID: "s1"}}},
		legacyEntity: {EntityID: legacyEntity, EdgesRemoved: []icgapp.EdgeRef{{ID: "l1"}}},
	}}
	events := &spyEventStore{}
	svc := depapp.NewManifestService(depapp.ManifestPorts{
		Manifests: repo, Archive: &memArchive{}, Graph: graphWith(siteGraph(siteEntity, legacyEntity), rm), Changes: newManifestChangeLog(events),
	}, retireClock{})
	src := icgConsumptionSource{manifests: svc}
	if got := consumedServices(t, src); !reflect.DeepEqual(got, []string{"client-portal", "core-api"}) {
		t.Fatalf("before the retire the derivation reads %v", got)
	}

	res, err := svc.Retire(context.Background(), depapp.RetireRequest{WorkspaceID: "WS-1", Service: "client-portal", Env: deploy.EnvDev, Reason: "stale", Actor: "sess-1"})
	if err != nil {
		t.Fatalf("retire: %v", err)
	}
	if res.EntityID != siteEntity || !reflect.DeepEqual(res.EntityIDs, []string{siteEntity, legacyEntity}) || !res.EntityRemoved || !res.AuditRecorded {
		t.Errorf("result = %+v", res)
	}
	if got := consumedServices(t, src); !reflect.DeepEqual(got, []string{"core-api"}) {
		t.Errorf("after the retire the derivation reads %v, want core-api only", got)
	}
	if len(rm.calls) != 2 || rm.calls[0].id != siteEntity || rm.calls[1].id != legacyEntity {
		t.Errorf("graph removals = %+v, want the site entity then the legacy entity", rm.calls)
	}
	if len(events.got) != 1 || events.got[0].EntityID != siteEntity || events.got[0].Reason != "manifest retire" {
		t.Errorf("audit events = %+v, want one entry on %s", events.got, siteEntity)
	}
}
