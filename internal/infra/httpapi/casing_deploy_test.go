// Package httpapi_test — snake_case serialisation tests for deploy domain (CD-714).
package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// ── deploy.Pipeline ───────────────────────────────────────────────────────────

func TestDeployPipelineCasingSnakeCase(t *testing.T) {
	p := deploy.Pipeline{
		ID:      "pl-001",
		Service: "auth-svc",
		Env:     deploy.EnvDev,
		Status:  deploy.PipelineStatusPending,
		Stage:   deploy.StagePreflight,
		Version: "v1.0",
		History: []deploy.PipelineEvent{},
	}
	m := mustMarshal(t, p)

	assertKey(t, m, "id")
	assertKey(t, m, "service")
	assertKey(t, m, "env")
	assertKey(t, m, "status")
	assertKey(t, m, "stage")
	assertKey(t, m, "version")
	assertKey(t, m, "history")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "Service")
	refuseKey(t, m, "Status")
	refuseKey(t, m, "Stage")
	refuseKey(t, m, "Version")
	refuseKey(t, m, "History")
}

// ── deploy.PipelineEvent ──────────────────────────────────────────────────────

func TestDeployPipelineEventCasingSnakeCase(t *testing.T) {
	ev := deploy.PipelineEvent{
		Status: deploy.PipelineStatusRunning,
		Stage:  deploy.StageDeploy,
		At:     time.Now(),
		Note:   "started",
	}
	m := mustMarshal(t, ev)

	assertKey(t, m, "status")
	assertKey(t, m, "stage")
	assertKey(t, m, "at")
	assertKey(t, m, "note")

	refuseKey(t, m, "Status")
	refuseKey(t, m, "Stage")
	refuseKey(t, m, "At")
	refuseKey(t, m, "Note")
}

// ── deploy.Gate ───────────────────────────────────────────────────────────────

func TestDeployGateCasingSnakeCase(t *testing.T) {
	g := deploy.Gate{
		Pipeline:   "pl-001",
		Stage:      deploy.StagePreflight,
		Name:       "smoke",
		Status:     deploy.GateStatusPending,
		Evidence:   "",
		ResolvedAt: time.Time{},
	}
	m := mustMarshal(t, g)

	assertKey(t, m, "pipeline")
	assertKey(t, m, "stage")
	assertKey(t, m, "name")
	assertKey(t, m, "status")
	assertKey(t, m, "evidence")
	assertKey(t, m, "resolved_at")

	refuseKey(t, m, "Pipeline")
	refuseKey(t, m, "Stage")
	refuseKey(t, m, "Name")
	refuseKey(t, m, "Status")
	refuseKey(t, m, "Evidence")
	refuseKey(t, m, "ResolvedAt")
}

// ── deploy.Manifest — DTO boundary test (snake_case via toManifestDTO) ─────────

func TestDeployManifestDTOCasing(t *testing.T) {
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	m, _ := deploy.NewManifest(
		"auth-svc",
		deploy.EnvDev,
		"img:v1",
		[]deploy.ServiceSpec{{Name: "redis", Version: "7"}},
		[]deploy.EnvVar{{Key: "DB_URL", Value: "postgres://localhost/db", Secret: false}},
		[]deploy.Flag{{Name: "ff_new_flow", Enabled: true}},
		[]deploy.IAMBinding{{Member: "sa@proj.iam", Role: "roles/run.invoker"}},
		[]string{"sa@proj.iam"},
		[]string{"sub-events"},
		deploy.NetworkSpec{VPC: "main-vpc", Subnet: "default", IngressInternal: true},
		deploy.WorkloadSpec{CPU: "1", Memory: "512Mi", MinInstances: 1, MaxInstances: 5},
		false,
	)
	mSvc.manifest = m
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/deploy.manifest-get",
		"application/json", bytes.NewBufferString(`{"service":"auth-svc","env":"dev"}`))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}

	assertKey(t, body, "service")
	assertKey(t, body, "env")
	assertKey(t, body, "image")
	assertKey(t, body, "services")
	assertKey(t, body, "env_vars")
	assertKey(t, body, "flags")
	assertKey(t, body, "iam")
	assertKey(t, body, "service_accounts")
	assertKey(t, body, "subscriptions")
	assertKey(t, body, "network")
	assertKey(t, body, "workload")
	assertKey(t, body, "use_groups")

	refuseKey(t, body, "Service")
	refuseKey(t, body, "Env")
	refuseKey(t, body, "Image")
	refuseKey(t, body, "Services")
	refuseKey(t, body, "EnvVars")
	refuseKey(t, body, "Flags")
	refuseKey(t, body, "IAM")
	refuseKey(t, body, "ServiceAccounts")
	refuseKey(t, body, "Subscriptions")
	refuseKey(t, body, "Network")
	refuseKey(t, body, "Workload")
	refuseKey(t, body, "UseGroups")

	envVars, ok := body["env_vars"].([]any)
	if !ok || len(envVars) == 0 {
		t.Fatal("env_vars must be a non-empty array")
	}
	ev := envVars[0].(map[string]any)
	assertKey(t, ev, "key")
	assertKey(t, ev, "value")
	assertKey(t, ev, "secret")
	refuseKey(t, ev, "Key")
	refuseKey(t, ev, "Value")
	refuseKey(t, ev, "Secret")

	network, ok := body["network"].(map[string]any)
	if !ok {
		t.Fatal("network must be an object")
	}
	assertKey(t, network, "vpc")
	assertKey(t, network, "subnet")
	assertKey(t, network, "ingress_internal")
	refuseKey(t, network, "VPC")
	refuseKey(t, network, "Subnet")
	refuseKey(t, network, "IngressInternal")

	workload, ok := body["workload"].(map[string]any)
	if !ok {
		t.Fatal("workload must be an object")
	}
	assertKey(t, workload, "cpu")
	assertKey(t, workload, "memory")
	assertKey(t, workload, "min_instances")
	assertKey(t, workload, "max_instances")
	refuseKey(t, workload, "CPU")
	refuseKey(t, workload, "Memory")
	refuseKey(t, workload, "MinInstances")
	refuseKey(t, workload, "MaxInstances")
}

// ── HTTP boundary: deploy.pipeline-status emits snake_case ───────────────────

func TestDeployPipelineStatusHTTPCasing(t *testing.T) {
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	pSvc.pipeline = deploy.Pipeline{
		ID:      "pl-999",
		Service: "auth-svc",
		Env:     deploy.EnvDev,
		Status:  deploy.PipelineStatusRunning,
		Stage:   deploy.StageDeploy,
		Version: "v2.0",
		History: []deploy.PipelineEvent{
			{Status: deploy.PipelineStatusPending, Stage: deploy.StagePreflight, At: time.Now(), Note: "init"},
		},
	}
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/deploy.pipeline-status",
		"application/json", bytes.NewBufferString(`{"id":"pl-999"}`))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}

	assertKey(t, body, "id")
	assertKey(t, body, "service")
	assertKey(t, body, "status")
	assertKey(t, body, "stage")
	assertKey(t, body, "version")
	assertKey(t, body, "history")

	refuseKey(t, body, "ID")
	refuseKey(t, body, "Service")
	refuseKey(t, body, "Status")
	refuseKey(t, body, "Stage")
	refuseKey(t, body, "Version")
	refuseKey(t, body, "History")

	history, ok := body["history"].([]any)
	if !ok || len(history) == 0 {
		t.Fatal("history must be a non-empty array")
	}
	ev := history[0].(map[string]any)
	assertKey(t, ev, "status")
	assertKey(t, ev, "stage")
	assertKey(t, ev, "at")
	assertKey(t, ev, "note")
	refuseKey(t, ev, "Status")
	refuseKey(t, ev, "Stage")
	refuseKey(t, ev, "At")
	refuseKey(t, ev, "Note")
}

// ── HTTP boundary: deploy.gate-list emits snake_case ─────────────────────────

func TestDeployGateListHTTPCasing(t *testing.T) {
	now := time.Now()
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	gSvc.gates = []deploy.Gate{
		{Pipeline: "pl-001", Stage: deploy.StagePreflight, Name: "smoke",
			Status: deploy.GateStatusPassed, Evidence: "ok", ResolvedAt: now},
	}
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/deploy.gate-list",
		"application/json", bytes.NewBufferString(`{"pipeline_id":"pl-001"}`))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var gates []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&gates); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(gates) == 0 {
		t.Fatal("expected at least one gate in response")
	}
	g := gates[0]

	assertKey(t, g, "pipeline")
	assertKey(t, g, "stage")
	assertKey(t, g, "name")
	assertKey(t, g, "status")
	assertKey(t, g, "evidence")
	assertKey(t, g, "resolved_at")

	refuseKey(t, g, "Pipeline")
	refuseKey(t, g, "Stage")
	refuseKey(t, g, "Name")
	refuseKey(t, g, "Status")
	refuseKey(t, g, "Evidence")
	refuseKey(t, g, "ResolvedAt")
}
