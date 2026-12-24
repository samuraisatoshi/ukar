package depapp_test

import (
	"context"
	"testing"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

type reFakeManifestRepo struct{ list []deploy.Manifest }

func (f *reFakeManifestRepo) GetManifest(_ context.Context, _ string, _ deploy.Env) (deploy.Manifest, error) {
	return deploy.Manifest{}, deploy.ErrNotFound
}
func (f *reFakeManifestRepo) SaveManifest(_ context.Context, _ deploy.Manifest) error { return nil }
func (f *reFakeManifestRepo) DeleteManifest(_ context.Context, _ string, _ deploy.Env) error {
	return nil
}
func (f *reFakeManifestRepo) ListManifests(_ context.Context, _ deploy.Env) ([]deploy.Manifest, error) {
	return f.list, nil
}

type reFakeReader struct {
	byService map[string]deploy.LiveServiceConfig
}

func (r *reFakeReader) Provider() string { return "gcp" }
func (r *reFakeReader) ReadService(_ context.Context, _, _, service string) (deploy.LiveServiceConfig, error) {
	return r.byService[service], nil
}

func TestReverseEngineer_Audit(t *testing.T) {
	repo := &reFakeManifestRepo{list: []deploy.Manifest{
		{Service: "api", Env: "qa", EnvVars: []deploy.EnvVar{{Key: "FOO"}}},
		{Service: "worker", Env: "qa", EnvVars: []deploy.EnvVar{{Key: "FOO"}}},
	}}
	reader := &reFakeReader{byService: map[string]deploy.LiveServiceConfig{
		"api":    {Found: true, VPCConnector: "acme-api-connector", VPCEgress: "private-ranges-only", EnvKeys: []string{"FOO"}},
		"worker": {Found: true, VPCConnector: "", VPCEgress: "", EnvKeys: []string{"FOO"}}, // sem connector -> gap (o caso real)
	}}
	svc := depapp.NewReverseEngineerService(repo, reader)

	report, err := svc.Audit(context.Background(), "acme-api-qa", "southamerica-east1", "qa")
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	if report.Ok {
		t.Error("report.Ok must be false when a service has gaps")
	}
	if len(report.Services) != 2 {
		t.Fatalf("want 2 service audits, got %d", len(report.Services))
	}
	var apiGaps, workerGaps int
	for _, s := range report.Services {
		switch s.Service {
		case "api":
			apiGaps = len(s.Gaps)
		case "worker":
			workerGaps = len(s.Gaps)
		}
	}
	if apiGaps != 0 {
		t.Errorf("api (healthy) should have no gaps, got %d", apiGaps)
	}
	if workerGaps == 0 {
		t.Error("worker (sem connector) should have gaps")
	}
}

func TestReverseEngineer_RequiresProjectRegion(t *testing.T) {
	svc := depapp.NewReverseEngineerService(&reFakeManifestRepo{}, &reFakeReader{})
	if _, err := svc.Audit(context.Background(), "", "r", "qa"); err == nil {
		t.Error("expected error for empty project")
	}
}

// reFakeSink records the fields merged per (env,type,name) key.
type reFakeSink struct {
	calls   map[string]map[string]string
	missing map[string]bool // names to report as not-found (skip)
}

func (s *reFakeSink) MergeEntityMetadata(_ context.Context, env, entityType, name string, fields map[string]string) (bool, error) {
	if s.missing[name] {
		return false, nil
	}
	if s.calls == nil {
		s.calls = map[string]map[string]string{}
	}
	s.calls[env+":"+entityType+":"+name] = fields
	return true, nil
}

func TestReverseEngineer_ReconcileToGraph_WritesLiveConfig(t *testing.T) {
	repo := &reFakeManifestRepo{list: []deploy.Manifest{
		{Service: "api", Env: "qa"},
		{Service: "ghost", Env: "qa"}, // not live -> skipped
	}}
	reader := &reFakeReader{byService: map[string]deploy.LiveServiceConfig{
		"api":   {Found: true, VPCConnector: "acme-api-connector", VPCEgress: "private-ranges-only", EnvKeys: []string{"FOO", "BAR"}, StartupProbe: true, ServiceAccount: "api-sa@acme-api-qa.iam.gserviceaccount.com"},
		"ghost": {Found: false},
	}}
	sink := &reFakeSink{}
	svc := depapp.NewReverseEngineerService(repo, reader)
	svc.SetGraphSink(sink)

	res, err := svc.ReconcileToGraph(context.Background(), "acme-api-qa", "southamerica-east1", "qa")
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(res.Updated) != 1 || res.Updated[0] != "api" {
		t.Fatalf("updated = %v, want [api]", res.Updated)
	}
	if len(res.Skipped) != 1 || res.Skipped[0] != "ghost" {
		t.Fatalf("skipped = %v, want [ghost]", res.Skipped)
	}
	got := sink.calls["qa:service:api"]
	if got["vpc_connector"] != "acme-api-connector" || got["vpc_egress"] != "private-ranges-only" {
		t.Errorf("merged fields missing vpc config: %+v", got)
	}
	if got["startup_probe"] != "true" || got["observed"] != "true" {
		t.Errorf("merged fields missing flags: %+v", got)
	}
	if got["observed_service_account"] != "api-sa@acme-api-qa.iam.gserviceaccount.com" {
		t.Errorf("observed_service_account = %q, want the live account", got["observed_service_account"])
	}
	if got["live_env_keys"] != "BAR,FOO" { // sorted
		t.Errorf("live_env_keys = %q, want sorted BAR,FOO", got["live_env_keys"])
	}
}

func TestReverseEngineer_ReconcileToGraph_Idempotent(t *testing.T) {
	repo := &reFakeManifestRepo{list: []deploy.Manifest{{Service: "api", Env: "qa"}}}
	reader := &reFakeReader{byService: map[string]deploy.LiveServiceConfig{
		"api": {Found: true, VPCConnector: "conn", EnvKeys: []string{"B", "A"}},
	}}
	svc := depapp.NewReverseEngineerService(repo, reader)

	sink1 := &reFakeSink{}
	svc.SetGraphSink(sink1)
	if _, err := svc.ReconcileToGraph(context.Background(), "p", "r", "qa"); err != nil {
		t.Fatal(err)
	}
	sink2 := &reFakeSink{}
	svc.SetGraphSink(sink2)
	if _, err := svc.ReconcileToGraph(context.Background(), "p", "r", "qa"); err != nil {
		t.Fatal(err)
	}
	a, b := sink1.calls["qa:service:api"], sink2.calls["qa:service:api"]
	if len(a) != len(b) {
		t.Fatalf("non-deterministic field count: %d vs %d", len(a), len(b))
	}
	for k, v := range a {
		if b[k] != v {
			t.Errorf("field %q differs across runs: %q vs %q", k, v, b[k])
		}
	}
}

func TestReverseEngineer_ReconcileToGraph_NoSink(t *testing.T) {
	svc := depapp.NewReverseEngineerService(&reFakeManifestRepo{}, &reFakeReader{})
	if _, err := svc.ReconcileToGraph(context.Background(), "p", "r", "qa"); err == nil {
		t.Error("expected error when graph sink is not configured")
	}
}
