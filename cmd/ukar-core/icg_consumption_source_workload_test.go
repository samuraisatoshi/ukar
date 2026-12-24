package main

// CD-DEPLOY-DERIVE-STATIC-SITE: the consumption source gives the derivation the workload type of each manifest.

import (
	"context"
	"reflect"
	"sort"
	"testing"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

func TestIcgConsumptionSource_CarriesTheWorkloadTypeOfEachManifest(t *testing.T) {
	repo := &memManifests{items: map[string]deploy.Manifest{}}
	for name, wt := range map[string]deploy.WorkloadType{
		"client-portal": deploy.WorkloadStaticSite, "core-api": deploy.WorkloadCloudRun, "edge": deploy.WorkloadGoBinary, "legacy": "",
	} {
		if err := repo.SaveManifest(context.Background(), deploy.Manifest{Service: name, Env: deploy.EnvDev, WorkloadType: wt}); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	svc := depapp.NewManifestService(depapp.ManifestPorts{Manifests: repo}, retireClock{})
	got, err := icgConsumptionSource{manifests: svc}.Consumptions(context.Background(), "dev")
	if err != nil {
		t.Fatalf("consumptions: %v", err)
	}
	workloads := map[string]string{}
	for _, c := range got {
		workloads[c.Service] = c.Workload
	}
	want := map[string]string{"client-portal": "static-site", "core-api": "cloud-run", "edge": "go-binary", "legacy": ""}
	if !reflect.DeepEqual(workloads, want) {
		t.Errorf("workloads = %v, want %v", workloads, want)
	}
}

// The graph package does not import the deploy domain, so it holds its own copy of the value.
func TestWorkloadStaticSite_IsTheValueOfTheDeployDomain(t *testing.T) {
	if icgapp.WorkloadStaticSite != string(deploy.WorkloadStaticSite) {
		t.Errorf("icgapp.WorkloadStaticSite = %q, deploy.WorkloadStaticSite = %q", icgapp.WorkloadStaticSite, deploy.WorkloadStaticSite)
	}
}

// The type that the graph gives to a manifest follows the manifest through the whole chain.
func TestTheEntityTypeFollowsTheManifestThroughTheSource(t *testing.T) {
	repo := &memManifests{items: map[string]deploy.Manifest{}}
	_ = repo.SaveManifest(context.Background(), deploy.Manifest{Service: "client-portal", Env: deploy.EnvDev, WorkloadType: deploy.WorkloadStaticSite})
	_ = repo.SaveManifest(context.Background(), deploy.Manifest{Service: "core-api", Env: deploy.EnvDev})
	svc := depapp.NewManifestService(depapp.ManifestPorts{Manifests: repo}, retireClock{})
	got, err := icgConsumptionSource{manifests: svc}.Consumptions(context.Background(), "dev")
	if err != nil {
		t.Fatalf("consumptions: %v", err)
	}
	ids := []string{}
	for _, c := range got {
		ids = append(ids, icgapp.ManifestEntityID("dev", c.Workload, c.Service))
	}
	sort.Strings(ids)
	if want := []string{"dev:firebase_hosting_site:client-portal", "dev:service:core-api"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("entity ids = %v, want %v", ids, want)
	}
}
