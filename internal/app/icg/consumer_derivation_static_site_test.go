package icgapp_test

// CD-DEPLOY-DERIVE-STATIC-SITE: the derivation gives a static-site manifest the entity type firebase_hosting_site,
// keeps the type service for every other workload, and never touches an entity that exists.

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

const (
	siteID   = "dev:firebase_hosting_site:client-portal"
	legacyID = "dev:service:client-portal"
)

func deriveDev(t *testing.T, store *derivStore, items ...icgapp.ServiceConsumption) icgapp.DerivationReport {
	t.Helper()
	rep, err := newDerivation(store, fakeConsumption{items: items}).Derive(context.Background(), testWorkspaceID, "dev")
	if err != nil {
		t.Fatalf("Derive: %v", err)
	}
	return rep
}

func edgesFrom(store *derivStore, from string) []string {
	var to []string
	for _, e := range store.edges {
		if e.FromID == from && e.RelationType == icgapp.RelationUses {
			to = append(to, e.ToID)
		}
	}
	sort.Strings(to)
	return to
}

func TestDerive_AStaticSiteGetsTheTypeFirebaseHostingSite(t *testing.T) {
	store := newDerivStore()
	store.addEntity(icg.Entity{ID: "dev:config_param:API_URL", TypeID: icgapp.TypeConfigParam, Env: "dev", Name: "API_URL"})
	rep := deriveDev(t, store, icgapp.ServiceConsumption{
		Service: "client-portal", Workload: "static-site", SecretRefs: []string{"portal-key:3"}, ParamKeys: []string{"API_URL"},
	})
	site, ok := store.entities[siteID]
	if !ok {
		t.Fatalf("the static site must get the id %s: %v", siteID, keysOf(store))
	}
	if site.TypeID != "firebase_hosting_site" || site.Env != "dev" || site.Name != "client-portal" || site.WorkspaceID != testWorkspaceID {
		t.Errorf("entity = %+v", site)
	}
	var meta map[string]string
	if err := json.Unmarshal(site.Metadata, &meta); err != nil || meta["source"] != icgapp.SourceManifest {
		t.Errorf("metadata = %s (%v), want source=manifest", site.Metadata, err)
	}
	if _, has := store.entities[legacyID]; has {
		t.Errorf("a static site must not get a service entity: %v", keysOf(store))
	}
	if want := []string{"dev:config_param:API_URL", "dev:secret:portal-key"}; !reflect.DeepEqual(edgesFrom(store, siteID), want) {
		t.Errorf("uses edges from the site = %v, want %v", edgesFrom(store, siteID), want)
	}
	if rep.Services != 1 || rep.Entities != 2 || rep.Edges != 2 {
		t.Errorf("report = %+v, want 1 service, 2 entities (site and secret), 2 edges", rep)
	}
}

func TestDerive_EveryOtherWorkloadKeepsTheTypeService(t *testing.T) {
	for _, workload := range []string{"", "cloud-run", "go-binary", "a-new-workload-type"} {
		store := newDerivStore()
		deriveDev(t, store, icgapp.ServiceConsumption{Service: "core-api", Workload: workload})
		e, ok := store.entities["dev:service:core-api"]
		if !ok || e.TypeID != "service" {
			t.Errorf("workload %q: entity = %+v (found %v), want type service: %v", workload, e, ok, keysOf(store))
		}
		if len(store.entities) != 1 {
			t.Errorf("workload %q: entities = %v, want the service only", workload, keysOf(store))
		}
	}
}

func TestDerive_ASiteAndAServiceShareASecretEachWithItsOwnType(t *testing.T) {
	store := newDerivStore()
	rep := deriveDev(t, store,
		icgapp.ServiceConsumption{Service: "client-portal", Workload: "static-site", SecretRefs: []string{"shared-key"}},
		icgapp.ServiceConsumption{Service: "core-api", Workload: "cloud-run", SecretRefs: []string{"shared-key"}},
	)
	if store.entities[siteID].TypeID != "firebase_hosting_site" || store.entities["dev:service:core-api"].TypeID != "service" {
		t.Errorf("types: site=%q api=%q", store.entities[siteID].TypeID, store.entities["dev:service:core-api"].TypeID)
	}
	for _, from := range []string{siteID, "dev:service:core-api"} {
		if want := []string{"dev:secret:shared-key"}; !reflect.DeepEqual(edgesFrom(store, from), want) {
			t.Errorf("uses edges from %s = %v, want %v", from, edgesFrom(store, from), want)
		}
	}
	if rep.Entities != 3 || rep.Edges != 2 {
		t.Errorf("report = %+v, want 3 entities and 2 edges", rep)
	}
}

// The state before the fix: an old derivation made a service entity for the static site, with its uses edge.
// The new derivation leaves that entity as it is, makes the new entity beside it, and a second run changes nothing.
func TestDerive_TheLegacyServiceEntityOfAStaticSiteIsNotTouched(t *testing.T) {
	store := newDerivStore()
	legacyMeta := json.RawMessage(`{"source":"manifest","note":"made by the old derivation"}`)
	store.addEntity(icg.Entity{ID: legacyID, TypeID: icgapp.TypeService, Env: "dev", Name: "client-portal", WorkspaceID: testWorkspaceID, Metadata: legacyMeta})
	store.addEntity(icg.Entity{ID: "dev:secret:portal-key", TypeID: icgapp.TypeSecret, Env: "dev", Name: "portal-key"})
	legacyEdge := icg.Edge{ID: icgapp.EdgeID(legacyID, icgapp.RelationUses, "dev:secret:portal-key"), WorkspaceID: testWorkspaceID, FromID: legacyID, ToID: "dev:secret:portal-key", RelationType: icgapp.RelationUses}
	store.edges = append(store.edges, legacyEdge)
	item := icgapp.ServiceConsumption{Service: "client-portal", Workload: "static-site", SecretRefs: []string{"portal-key"}}

	first := deriveDev(t, store, item)
	legacy := store.entities[legacyID]
	if legacy.TypeID != "service" || !reflect.DeepEqual(legacy.Metadata, legacyMeta) {
		t.Errorf("the legacy entity changed: %+v", legacy)
	}
	if !reflect.DeepEqual(edgesFrom(store, legacyID), []string{"dev:secret:portal-key"}) {
		t.Errorf("the legacy edge changed: %v", edgesFrom(store, legacyID))
	}
	if store.entities[siteID].TypeID != "firebase_hosting_site" {
		t.Errorf("the new entity is missing beside the legacy one: %v", keysOf(store))
	}
	if first.Entities != 1 {
		t.Errorf("first run made %d entities, want 1 (the site; the secret exists)", first.Entities)
	}
	before := len(store.entities)
	edgesBefore := len(store.edges)
	second := deriveDev(t, store, item)
	if second.Entities != 0 || len(store.entities) != before || len(store.edges) != edgesBefore {
		t.Errorf("a second run must change nothing: report=%+v entities %d->%d edges %d->%d", second, before, len(store.entities), edgesBefore, len(store.edges))
	}
}

func TestDerive_AnExistingHostingSiteEntityIsNotTouched(t *testing.T) {
	store := newDerivStore()
	discovered := json.RawMessage(`{"source":"discovery"}`)
	store.addEntity(icg.Entity{ID: siteID, TypeID: icgapp.TypeFirebaseHostingSite, Env: "dev", Name: "client-portal", WorkspaceID: testWorkspaceID, Metadata: discovered})
	rep := deriveDev(t, store, icgapp.ServiceConsumption{Service: "client-portal", Workload: "static-site"})
	if got := store.entities[siteID]; !reflect.DeepEqual(got.Metadata, discovered) {
		t.Errorf("the existing entity changed: %+v", got)
	}
	if rep.Entities != 0 || len(store.entities) != 1 {
		t.Errorf("report = %+v, entities = %v, want nothing made", rep, keysOf(store))
	}
}
