//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

const deployWorkspace = "ws-deploy-test"

// TestPgDeployManifestRoundTrip verifies JSONB save/get round-trip for a
// Manifest with all nested slice fields, and that ListManifests filters by env.
func TestPgDeployManifestRoundTrip(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgDeployManifestRepo(pool, deployWorkspace)

	m := deploy.Manifest{
		Service: "svc-a",
		Env:     deploy.EnvStaging,
		Image:   "registry.example.com/svc-a:v1.2.3",
		Services: []deploy.ServiceSpec{
			{Name: "redis", Version: "7"},
		},
		EnvVars: []deploy.EnvVar{
			{Key: "FOO", Value: "bar"},
			{Key: "SECRET_KEY", Secret: true},
		},
		Flags: []deploy.Flag{
			{Name: "new-ui", Enabled: true},
		},
		IAM: []deploy.IAMBinding{
			{Member: "serviceAccount:sa@proj.iam.gserviceaccount.com", Role: "roles/run.invoker"},
		},
		ServiceAccounts: []string{"sa@proj.iam.gserviceaccount.com"},
		Subscriptions:   []string{"events-sub"},
		Network: deploy.NetworkSpec{
			VPC:             "default",
			Subnet:          "default",
			IngressInternal: true,
		},
		Workload: deploy.WorkloadSpec{
			CPU:          "1",
			Memory:       "512Mi",
			MinInstances: 1,
			MaxInstances: 3,
		},
		UseGroups: true,
	}

	if err := repo.SaveManifest(ctx, m); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, err := repo.GetManifest(ctx, "svc-a", deploy.EnvStaging)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Image != m.Image {
		t.Errorf("image mismatch: got %q want %q", got.Image, m.Image)
	}
	if len(got.EnvVars) != 2 || got.EnvVars[0].Key != "FOO" {
		t.Errorf("env vars not round-tripped: %+v", got.EnvVars)
	}
	if len(got.IAM) != 1 || got.IAM[0].Role != "roles/run.invoker" {
		t.Errorf("IAM not round-tripped: %+v", got.IAM)
	}
	if !got.UseGroups {
		t.Error("UseGroups not round-tripped")
	}

	// Idempotent save (update image).
	m.Image = "registry.example.com/svc-a:v1.2.4"
	if err := repo.SaveManifest(ctx, m); err != nil {
		t.Fatalf("re-save: %v", err)
	}
	got2, _ := repo.GetManifest(ctx, "svc-a", deploy.EnvStaging)
	if got2.Image != "registry.example.com/svc-a:v1.2.4" {
		t.Errorf("update not persisted: %q", got2.Image)
	}

	// ErrNotFound for unknown service.
	_, err = repo.GetManifest(ctx, "no-such-svc", deploy.EnvProd)
	if !errors.Is(err, deploy.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}

	// Save second manifest (dev) for ListManifests.
	m2 := deploy.Manifest{Service: "svc-b", Env: deploy.EnvDev, Image: "img:dev"}
	if err := repo.SaveManifest(ctx, m2); err != nil {
		t.Fatalf("save m2: %v", err)
	}

	// ListManifests filtered by staging should return 1.
	stagingList, err := repo.ListManifests(ctx, deploy.EnvStaging)
	if err != nil {
		t.Fatalf("list staging: %v", err)
	}
	if len(stagingList) != 1 || stagingList[0].Service != "svc-a" {
		t.Errorf("list staging: %+v", stagingList)
	}

	// ListManifests with empty env returns all.
	all, err := repo.ListManifests(ctx, "")
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if len(all) != 2 {
		t.Errorf("expected 2 manifests, got %d", len(all))
	}
}

// TestPgDeployPipelineSaveGetWithEvents verifies pipeline upsert + history
// hydration and ListByService.
func TestPgDeployPipelineSaveGetWithEvents(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	pipeRepo := postgres.NewPgDeployPipelineRepo(pool, deployWorkspace)

	now := time.Now().UTC().Truncate(time.Millisecond)

	p := deploy.Pipeline{
		ID:      "pipe-001",
		Service: "svc-x",
		Env:     deploy.EnvDev,
		Status:  deploy.PipelineStatusRunning,
		Stage:   deploy.StageDeploy,
		Version: "v2.0.0",
		History: []deploy.PipelineEvent{
			{Status: deploy.PipelineStatusPending, Stage: deploy.StagePreflight, At: now.Add(-2 * time.Minute), Note: "created"},
			{Status: deploy.PipelineStatusRunning, Stage: deploy.StageDeploy, At: now.Add(-1 * time.Minute), Note: "started"},
		},
	}

	if err := pipeRepo.SavePipeline(ctx, p); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, err := pipeRepo.GetPipeline(ctx, "pipe-001")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Service != "svc-x" || got.Version != "v2.0.0" {
		t.Errorf("pipeline fields mismatch: %+v", got)
	}
	if len(got.History) != 2 {
		t.Fatalf("expected 2 events, got %d", len(got.History))
	}
	if got.History[0].Note != "created" || got.History[1].Note != "started" {
		t.Errorf("event notes: %+v", got.History)
	}
	if got.History[0].Status != deploy.PipelineStatusPending {
		t.Errorf("event[0] status: %s", got.History[0].Status)
	}

	// Idempotent save with updated status and additional event.
	p.Status = deploy.PipelineStatusPromoted
	p.Stage = deploy.StageDone
	p.History = append(p.History, deploy.PipelineEvent{
		Status: deploy.PipelineStatusPromoted,
		Stage:  deploy.StageDone,
		At:     now,
		Note:   "promoted",
	})
	if err := pipeRepo.SavePipeline(ctx, p); err != nil {
		t.Fatalf("re-save: %v", err)
	}
	got2, _ := pipeRepo.GetPipeline(ctx, "pipe-001")
	if got2.Status != deploy.PipelineStatusPromoted {
		t.Errorf("status not updated: %s", got2.Status)
	}
	if len(got2.History) != 3 {
		t.Errorf("expected 3 events after update, got %d", len(got2.History))
	}

	// ErrNotFound for unknown id.
	_, err = pipeRepo.GetPipeline(ctx, "no-such")
	if !errors.Is(err, deploy.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}

	// ListByService returns the one pipeline.
	list, err := pipeRepo.ListByService(ctx, "svc-x")
	if err != nil {
		t.Fatalf("list by service: %v", err)
	}
	if len(list) != 1 || list[0].ID != "pipe-001" {
		t.Errorf("list by service: %+v", list)
	}

	// ListByService for unknown service returns empty slice.
	empty, err := pipeRepo.ListByService(ctx, "no-service")
	if err != nil {
		t.Fatalf("list empty: %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("expected empty list, got %d", len(empty))
	}
}

// TestPgDeployGateSaveListByStage verifies gate upsert and filtering by stage.
func TestPgDeployGateSaveListByStage(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	pipeRepo := postgres.NewPgDeployPipelineRepo(pool, deployWorkspace)
	gateRepo := postgres.NewPgDeployGateRepo(pool)

	// Create a parent pipeline first (gates FK to deploy_pipelines).
	p := deploy.Pipeline{
		ID:      "pipe-gate-001",
		Service: "svc-gate",
		Env:     deploy.EnvDev,
		Status:  deploy.PipelineStatusRunning,
		Stage:   deploy.StagePreflight,
		Version: "v1.0.0",
		History: []deploy.PipelineEvent{},
	}
	if err := pipeRepo.SavePipeline(ctx, p); err != nil {
		t.Fatalf("save pipeline: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Millisecond)

	gates := []deploy.Gate{
		{Pipeline: "pipe-gate-001", Stage: deploy.StagePreflight, Name: "lint", Status: deploy.GateStatusPassed, Evidence: "lint OK", ResolvedAt: now},
		{Pipeline: "pipe-gate-001", Stage: deploy.StagePreflight, Name: "unit-tests", Status: deploy.GateStatusPending},
		{Pipeline: "pipe-gate-001", Stage: deploy.StageDeploy, Name: "smoke-test", Status: deploy.GateStatusPending},
	}
	for _, g := range gates {
		if err := gateRepo.SaveGate(ctx, g); err != nil {
			t.Fatalf("save gate %q: %v", g.Name, err)
		}
	}

	// ListByPipeline returns all 3.
	all, err := gateRepo.ListByPipeline(ctx, "pipe-gate-001")
	if err != nil {
		t.Fatalf("list by pipeline: %v", err)
	}
	if len(all) != 3 {
		t.Errorf("expected 3 gates, got %d", len(all))
	}

	// ListByStage(preflight) returns 2.
	preflights, err := gateRepo.ListByStage(ctx, "pipe-gate-001", deploy.StagePreflight)
	if err != nil {
		t.Fatalf("list by stage: %v", err)
	}
	if len(preflights) != 2 {
		t.Errorf("expected 2 preflight gates, got %d", len(preflights))
	}

	// Evidence and ResolvedAt persisted for the lint gate.
	var lint deploy.Gate
	for _, g := range preflights {
		if g.Name == "lint" {
			lint = g
		}
	}
	if lint.Evidence != "lint OK" {
		t.Errorf("evidence not persisted: %q", lint.Evidence)
	}
	if lint.ResolvedAt.IsZero() {
		t.Error("resolved_at not persisted for lint gate")
	}

	// Idempotent: update lint gate to re-save with same status.
	lint.Evidence = "lint OK v2"
	if err := gateRepo.SaveGate(ctx, lint); err != nil {
		t.Fatalf("re-save gate: %v", err)
	}
	updated, _ := gateRepo.ListByStage(ctx, "pipe-gate-001", deploy.StagePreflight)
	var updatedLint deploy.Gate
	for _, g := range updated {
		if g.Name == "lint" {
			updatedLint = g
		}
	}
	if updatedLint.Evidence != "lint OK v2" {
		t.Errorf("evidence update not persisted: %q", updatedLint.Evidence)
	}

	// ListByStage for unknown pipeline returns empty.
	empty, err := gateRepo.ListByStage(ctx, "no-pipeline", deploy.StagePreflight)
	if err != nil {
		t.Fatalf("list stage empty: %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("expected empty, got %d", len(empty))
	}
}
