package icgapp_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// ─── helpers ──────────────────────────────────────────────────────────────────

func rule(t *testing.T, m map[string]any) json.RawMessage {
	t.Helper()
	b, _ := json.Marshal(m)
	return b
}

func makePolicy(t *testing.T, id string, domain icg.PolicyDomain, sev icg.PolicySeverity, spec map[string]any) icg.Policy {
	t.Helper()
	return icg.Policy{ID: id, Domain: domain, Severity: sev, Rule: rule(t, spec), Active: true, CreatedAt: time.Now()}
}

func entity(id, typeID, env, name string, meta map[string]any) icg.Entity {
	var raw json.RawMessage
	if meta != nil {
		raw, _ = json.Marshal(meta)
	}
	return icg.Entity{ID: id, TypeID: typeID, Env: env, Name: name, Metadata: raw, ComplianceStatus: icg.StatusUnknown}
}

// ─── tests ───────────────────────────────────────────────────────────────────

// TestEvaluator_MetadataCheck_Pass: entity has required service_account field.
func TestEvaluator_MetadataCheck_Pass(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("svc-1", "service", "prod", "api", map[string]any{"service_account": "sa@proj.iam.gserviceaccount.com"}))
	store.addEntity(entity("svc-2", "service", "prod", "worker", map[string]any{"service_account": "sa2@proj.iam.gserviceaccount.com"}))
	store.addEntity(entity("db-1", "cloud_sql", "prod", "main-db", nil))

	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "sa-required", icg.DomainIAM, icg.SeverityViolation, map[string]any{
			"for_type":  "service",
			"condition": "metadata.service_account != null",
			"message":   "service account required",
		}),
	}}

	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Violations > 0 {
		t.Errorf("expected 0 violations, got %d", report.Violations)
	}
	if report.Pass < 2 {
		t.Errorf("expected at least 2 pass results, got %d", report.Pass)
	}
}

// TestEvaluator_MetadataCheck_Fail: entity missing service_account → violation + gate closes.
func TestEvaluator_MetadataCheck_Fail(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("svc-1", "service", "prod", "api", nil)) // missing sa
	store.addEntity(entity("svc-2", "service", "prod", "worker", map[string]any{"service_account": "sa@proj.iam"}))
	store.addEntity(entity("bkt-1", "gcs_bucket", "prod", "assets", nil))

	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "sa-required", icg.DomainIAM, icg.SeverityViolation, map[string]any{
			"for_type":  "service",
			"condition": "metadata.service_account != null",
			"message":   "service account required",
		}),
	}}

	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Violations != 1 {
		t.Errorf("expected 1 violation, got %d", report.Violations)
	}
	// Gate should have closed.
	gate, _ := store.GetGate(context.Background(), testWorkspaceID, "prod")
	if gate.Status != icg.GateClosed {
		t.Errorf("expected gate to be closed after violation, got %s", gate.Status)
	}
	// Non-compliant entity should be updated.
	e, _ := store.GetEntity(context.Background(), testWorkspaceID, "svc-1")
	if e.ComplianceStatus != icg.StatusNonCompliant {
		t.Errorf("expected svc-1 to be non-compliant, got %s", e.ComplianceStatus)
	}
}

// TestEvaluator_RelationRequired_Pass: service has required 'uses_vpc' edge.
func TestEvaluator_RelationRequired_Pass(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("svc-1", "service", "prod", "api", nil))
	store.addEntity(entity("vpc-1", "vpc_connector", "prod", "vpc-main", nil))
	store.addEdge(icg.Edge{ID: "e1", FromID: "svc-1", ToID: "vpc-1", RelationType: "uses_vpc"})

	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "vpc-required", icg.DomainNetworking, icg.SeverityViolation, map[string]any{
			"check":              "must_have_relation",
			"for_type":           "service",
			"must_have_relation": "uses_vpc",
			"message":            "VPC connector required",
		}),
	}}

	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Violations > 0 {
		t.Errorf("expected 0 violations, got %d: %+v", report.Violations, report.Runs)
	}
}

// TestEvaluator_RelationRequired_Fail: service missing required 'uses_vpc' edge → warning.
func TestEvaluator_RelationRequired_Fail(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("svc-1", "service", "prod", "api", nil))
	store.addEntity(entity("svc-2", "service", "prod", "worker", nil))
	// No edges — both services are missing vpc relation.

	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "vpc-required", icg.DomainNetworking, icg.SeverityWarning, map[string]any{
			"check":              "must_have_relation",
			"for_type":           "service",
			"must_have_relation": "uses_vpc",
			"message":            "VPC connector recommended",
		}),
	}}

	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Warnings != 2 {
		t.Errorf("expected 2 warnings, got %d", report.Warnings)
	}
	// Gate should stay open (warnings don't close).
	gate, _ := store.GetGate(context.Background(), testWorkspaceID, "prod")
	if gate.Status == icg.GateClosed {
		t.Error("gate should stay open for warnings only")
	}
}

// TestEvaluator_SchemaParity_Pass: staging matches prod entity names.
func TestEvaluator_SchemaParity_Pass(t *testing.T) {
	store := newFakeStore()
	// Prod entities.
	store.addEntity(entity("svc-prod-1", "service", "prod", "api", nil))
	store.addEntity(entity("svc-prod-2", "service", "prod", "worker", nil))
	// Staging mirrors prod.
	store.addEntity(entity("svc-stg-1", "service", "staging", "api", nil))
	store.addEntity(entity("svc-stg-2", "service", "staging", "worker", nil))

	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "schema-parity", icg.DomainConfig, icg.SeverityWarning, map[string]any{
			"check":         "schema_parity",
			"entity_types":  []string{"service"},
			"reference_env": "prod",
		}),
	}}

	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "staging")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Warnings > 0 {
		t.Errorf("expected 0 warnings, got %d: %+v", report.Warnings, report.Runs)
	}
}

// TestEvaluator_SchemaParity_Fail: staging is missing a prod service → warning.
func TestEvaluator_SchemaParity_Fail(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("svc-prod-1", "service", "prod", "api", nil))
	store.addEntity(entity("svc-prod-2", "service", "prod", "worker", nil))
	store.addEntity(entity("svc-prod-3", "service", "prod", "scheduler", nil))
	// Staging only has two of three.
	store.addEntity(entity("svc-stg-1", "service", "staging", "api", nil))
	store.addEntity(entity("svc-stg-2", "service", "staging", "worker", nil))

	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "schema-parity", icg.DomainConfig, icg.SeverityWarning, map[string]any{
			"check":         "schema_parity",
			"entity_types":  []string{"service"},
			"reference_env": "prod",
		}),
	}}

	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "staging")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Warnings != 1 {
		t.Errorf("expected 1 parity warning, got %d", report.Warnings)
	}
}

// TestEvaluator_EvaluateEntity_Pass: entity-scoped eval skips schema_parity rules.
func TestEvaluator_EvaluateEntity_Pass(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("svc-1", "service", "prod", "api", map[string]any{"service_account": "sa@proj.iam"}))

	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "sa-required", icg.DomainIAM, icg.SeverityViolation, map[string]any{
			"for_type":  "service",
			"condition": "metadata.service_account != null",
			"message":   "sa required",
		}),
		// schema_parity rule — should be skipped in EvaluateEntity
		makePolicy(t, "schema-parity", icg.DomainConfig, icg.SeverityWarning, map[string]any{
			"check":         "schema_parity",
			"entity_types":  []string{"service"},
			"reference_env": "prod",
		}),
	}}

	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEntity(context.Background(), testWorkspaceID, "svc-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Violations > 0 {
		t.Errorf("expected 0 violations, got %d", report.Violations)
	}
}

// TestEvaluator_EvaluateEntity_Fail: entity missing metadata field → violation.
func TestEvaluator_EvaluateEntity_Fail(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("svc-1", "service", "prod", "api", nil)) // missing sa

	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "sa-required", icg.DomainIAM, icg.SeverityViolation, map[string]any{
			"for_type":  "service",
			"condition": "metadata.service_account != null",
			"message":   "sa required",
		}),
	}}

	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEntity(context.Background(), testWorkspaceID, "svc-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Violations != 1 {
		t.Errorf("expected 1 violation, got %d", report.Violations)
	}
}

// TestEvaluator_EvaluateAllEnvs: all-envs mode aggregates results across envs.
func TestEvaluator_EvaluateAllEnvs(t *testing.T) {
	store := newFakeStore()
	// 2 prod entities with sa, 1 dev entity without sa
	store.addEntity(entity("p1", "service", "prod", "api", map[string]any{"service_account": "sa@proj"}))
	store.addEntity(entity("p2", "service", "prod", "worker", map[string]any{"service_account": "sa2@proj"}))
	store.addEntity(entity("d1", "service", "dev", "api", nil)) // missing sa → violation

	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "sa-required", icg.DomainIAM, icg.SeverityViolation, map[string]any{
			"for_type":  "service",
			"condition": "metadata.service_account != null",
			"message":   "sa required",
		}),
	}}

	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateAllEnvs(context.Background(), testWorkspaceID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Violations != 1 {
		t.Errorf("expected 1 violation (dev/api), got %d", report.Violations)
	}
	if report.Pass < 2 {
		t.Errorf("expected ≥2 pass (prod entities), got %d", report.Pass)
	}
	if report.Env != "all" {
		t.Errorf("expected report.Env=all, got %q", report.Env)
	}
}

// TestService_GraphDiff: GraphDiff reports entities unique to each env.
func TestService_GraphDiff(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("p1", "service", "prod", "api", nil))
	store.addEntity(entity("p2", "service", "prod", "worker", nil))
	store.addEntity(entity("p3", "service", "prod", "scheduler", nil))
	store.addEntity(entity("d1", "service", "dev", "api", nil))
	store.addEntity(entity("d2", "service", "dev", "worker", nil))
	// scheduler missing in dev; dev has no unique entities

	ps := &fakePolicyStore{}
	svc := icgapp.NewService(store, ps)
	diff, err := svc.GraphDiff(context.Background(), testWorkspaceID, "prod", "dev")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(diff.OnlyInA) != 1 {
		t.Errorf("expected 1 only-in-prod, got %d: %v", len(diff.OnlyInA), diff.OnlyInA)
	}
	if diff.OnlyInA[0] != "service:scheduler" {
		t.Errorf("expected 'service:scheduler', got %q", diff.OnlyInA[0])
	}
	if len(diff.OnlyInB) != 0 {
		t.Errorf("expected 0 only-in-dev, got %d", len(diff.OnlyInB))
	}
}

// TestEvaluator_BucketNoLegacyProject_Fail: bucket with legacy project in metadata → violation.
func TestEvaluator_BucketNoLegacyProject_Fail(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("bkt-1", "bucket", "prod", "assets", map[string]any{"project": "legacy-sandbox-project"}))
	store.addEntity(entity("bkt-2", "bucket", "prod", "media", map[string]any{"project": "acme-prod"}))

	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "bucket-no-legacy-project", icg.DomainStorage, icg.SeverityViolation, map[string]any{
			"check":     "metadata_not_contains",
			"for_type":  "bucket",
			"field":     "project",
			"forbidden": "legacy-sandbox-project",
			"message":   "bucket must not reference legacy project",
		}),
	}}

	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Violations != 1 {
		t.Errorf("expected 1 violation (bkt-1 with legacy project), got %d", report.Violations)
	}
	if report.Pass != 1 {
		t.Errorf("expected 1 pass (bkt-2 with correct project), got %d", report.Pass)
	}
}

// TestEvaluator_BucketNoLegacyProject_Pass: buckets with canonical projects → no violations.
func TestEvaluator_BucketNoLegacyProject_Pass(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("bkt-1", "bucket", "prod", "assets", map[string]any{"project": "acme-prod"}))
	store.addEntity(entity("bkt-2", "bucket", "prod", "media", map[string]any{"project": "acme-prod"}))

	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "bucket-no-legacy-project", icg.DomainStorage, icg.SeverityViolation, map[string]any{
			"check":     "metadata_not_contains",
			"for_type":  "bucket",
			"field":     "project",
			"forbidden": "legacy-sandbox-project",
			"message":   "bucket must not reference legacy project",
		}),
	}}

	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Violations > 0 {
		t.Errorf("expected 0 violations, got %d", report.Violations)
	}
}

// TestEvaluator_SALeastPrivilege_Fail: SA with roles/editor → warning.
func TestEvaluator_SALeastPrivilege_Fail(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("sa-1", "service_account", "prod", "api-sa", map[string]any{"role": "roles/editor"}))
	store.addEntity(entity("sa-2", "service_account", "prod", "admin-sa", map[string]any{"role": "roles/owner"}))
	store.addEntity(entity("sa-3", "service_account", "prod", "worker-sa", map[string]any{"role": "roles/run.invoker"}))

	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "sa-least-privilege", icg.DomainIAM, icg.SeverityWarning, map[string]any{
			"check":            "metadata_not_in",
			"for_type":         "service_account",
			"field":            "role",
			"forbidden_values": []string{"roles/editor", "roles/owner"},
			"message":          "SA must not have editor/owner role",
		}),
	}}

	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Warnings != 2 {
		t.Errorf("expected 2 warnings (sa-1 and sa-2), got %d", report.Warnings)
	}
	if report.Pass != 1 {
		t.Errorf("expected 1 pass (sa-3 with least-privilege role), got %d", report.Pass)
	}
}

// TestEvaluator_SALeastPrivilege_Pass: SA with custom role → no warnings.
func TestEvaluator_SALeastPrivilege_Pass(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("sa-1", "service_account", "prod", "api-sa", map[string]any{"role": "roles/run.invoker"}))
	store.addEntity(entity("sa-2", "service_account", "prod", "sql-sa", map[string]any{"role": "roles/cloudsql.client"}))

	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "sa-least-privilege", icg.DomainIAM, icg.SeverityWarning, map[string]any{
			"check":            "metadata_not_in",
			"for_type":         "service_account",
			"field":            "role",
			"forbidden_values": []string{"roles/editor", "roles/owner"},
			"message":          "SA must not have editor/owner role",
		}),
	}}

	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Warnings > 0 {
		t.Errorf("expected 0 warnings, got %d", report.Warnings)
	}
}

// TestEvaluator_EnvFilter_Skip: policy scoped to prod is skipped in dev.
func TestEvaluator_EnvFilter_Skip(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("svc-1", "service", "dev", "api", nil))

	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "prod-only", icg.DomainIAM, icg.SeverityViolation, map[string]any{
			"for_type":   "service",
			"env_filter": "prod",
			"condition":  "metadata.service_account != null",
			"message":    "sa required in prod",
		}),
	}}

	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "dev")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.Violations > 0 {
		t.Errorf("expected 0 violations (policy skipped in dev), got %d", report.Violations)
	}
	if report.Skipped < 1 {
		t.Errorf("expected at least 1 skipped result, got %d", report.Skipped)
	}
}
