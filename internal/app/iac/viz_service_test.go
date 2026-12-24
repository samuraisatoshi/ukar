package iacapp

import (
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// viz is the shared VizService instance for all tests in this file.
// It is stateless so a package-level value is safe.
var viz = NewVizService()

// ---------------------------------------------------------------------------
// sanitizeID
// ---------------------------------------------------------------------------

func TestSanitizeID(t *testing.T) {
	cases := []struct{ in, want string }{
		{"hello", "hello"},
		{"hello-world", "hello_world"},
		{"payments-db", "payments_db"},
		{"DB_URL", "DB_URL"},
		{"a.b.c", "a_b_c"},
		{"A1_x", "A1_x"},
		{"", ""},
		{"123", "123"},
		{"has space", "has_space"},
		{"slash/path", "slash_path"},
	}
	for _, tc := range cases {
		got := sanitizeID(tc.in)
		if got != tc.want {
			t.Errorf("sanitizeID(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// ---------------------------------------------------------------------------
// isSecretField
// ---------------------------------------------------------------------------

func TestIsSecretField(t *testing.T) {
	cases := []struct {
		field  string
		secret bool
	}{
		{"api_secret", true},
		{"API_SECRET", true},
		{"db_password", true},
		{"PASSWORD", true},
		{"access_token", true},
		{"TOKEN", true},
		{"region", false},
		{"min_instances", false},
		{"image", false},
		{"", false},
	}
	for _, tc := range cases {
		got := isSecretField(tc.field)
		if got != tc.secret {
			t.Errorf("isSecretField(%q) = %v, want %v", tc.field, got, tc.secret)
		}
	}
}

// ---------------------------------------------------------------------------
// Topology
// ---------------------------------------------------------------------------

func TestTopologyHeader(t *testing.T) {
	out := viz.Topology(nil)
	if !strings.HasPrefix(out, "graph TD\n") {
		t.Errorf("Topology must start with 'graph TD\\n', got: %q", out)
	}
}

func TestTopologyEmpty(t *testing.T) {
	out := viz.Topology(nil)
	if out != "graph TD\n" {
		t.Errorf("empty Topology: want 'graph TD\\n', got %q", out)
	}
}

func TestTopologyNodeContents(t *testing.T) {
	domains := []iac.IaCDomain{
		{Name: "payments-db", Status: iac.DomainStatusApplied},
		{Name: "app-service", Status: iac.DomainStatusPlanned},
	}
	out := viz.Topology(domains)

	for _, want := range []string{
		"payments_db",  // sanitized id
		"payments-db",  // original name in label
		"applied",      // status in label
		"app_service",  // sanitized id
		"app-service",  // original name
		"planned",      // status
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Topology output missing %q:\n%s", want, out)
		}
	}
}

func TestTopologyEdges(t *testing.T) {
	domains := []iac.IaCDomain{
		{Name: "network", Status: iac.DomainStatusApplied},
		{Name: "db", Status: iac.DomainStatusApplied, DependsOn: []string{"network"}},
		{Name: "app", Status: iac.DomainStatusPlanned, DependsOn: []string{"db", "network"}},
	}
	out := viz.Topology(domains)

	for _, want := range []string{
		"network --> db",
		"network --> app",
		"db --> app",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Topology missing edge %q:\n%s", want, out)
		}
	}
}

func TestTopologyDeterministic(t *testing.T) {
	domains := []iac.IaCDomain{
		{Name: "z-svc", Status: iac.DomainStatusPlanned, DependsOn: []string{"b-dep", "a-dep"}},
		{Name: "a-svc", Status: iac.DomainStatusApplied},
	}
	first := viz.Topology(domains)
	second := viz.Topology(domains)
	if first != second {
		t.Errorf("Topology must be deterministic:\nfirst=%q\nsecond=%q", first, second)
	}
}

// ---------------------------------------------------------------------------
// ConfigGraph
// ---------------------------------------------------------------------------

func TestConfigGraphHeader(t *testing.T) {
	out := viz.ConfigGraph(nil, nil)
	if !strings.HasPrefix(out, "graph LR\n") {
		t.Errorf("ConfigGraph must start with 'graph LR\\n', got: %q", out)
	}
}

func TestConfigGraphSubgraphsAndNodes(t *testing.T) {
	matrix := iac.ConfigMatrix{
		"DB_URL": {
			iac.ConfigEnvDev:     iac.ConfigKey{Name: "DB_URL", Env: iac.ConfigEnvDev, Value: "postgres://dev", Secret: false},
			iac.ConfigEnvStaging: iac.ConfigKey{Name: "DB_URL", Env: iac.ConfigEnvStaging, Value: "postgres://stg", Secret: false},
		},
	}
	envs := []iac.ConfigEnv{iac.ConfigEnvDev, iac.ConfigEnvStaging}
	out := viz.ConfigGraph(matrix, envs)

	for _, want := range []string{
		"subgraph dev",
		"subgraph staging",
		"DB_URL",
		"postgres://dev",
		"postgres://stg",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("ConfigGraph missing %q:\n%s", want, out)
		}
	}
}

func TestConfigGraphSecretValueNeverEmitted(t *testing.T) {
	matrix := iac.ConfigMatrix{
		"API_SECRET": {
			iac.ConfigEnvDev: iac.ConfigKey{
				Name:   "API_SECRET",
				Env:    iac.ConfigEnvDev,
				Value:  "super-secret-plaintext",
				Secret: true,
			},
		},
		"PLAIN_KEY": {
			iac.ConfigEnvDev: iac.ConfigKey{
				Name:  "PLAIN_KEY",
				Env:   iac.ConfigEnvDev,
				Value: "visible-value",
			},
		},
	}
	envs := []iac.ConfigEnv{iac.ConfigEnvDev}
	out := viz.ConfigGraph(matrix, envs)

	if strings.Contains(out, "super-secret-plaintext") {
		t.Error("secret value MUST NOT appear in ConfigGraph output")
	}
	if !strings.Contains(out, "***") {
		t.Error("expected '***' mask for Secret key in output")
	}
	if !strings.Contains(out, "visible-value") {
		t.Error("non-secret value must appear in output")
	}
}

func TestConfigGraphDeterministic(t *testing.T) {
	matrix := iac.ConfigMatrix{
		"Z_KEY": {iac.ConfigEnvDev: iac.ConfigKey{Name: "Z_KEY", Env: iac.ConfigEnvDev, Value: "z"}},
		"A_KEY": {iac.ConfigEnvDev: iac.ConfigKey{Name: "A_KEY", Env: iac.ConfigEnvDev, Value: "a"}},
	}
	envs := []iac.ConfigEnv{iac.ConfigEnvDev}
	if a, b := viz.ConfigGraph(matrix, envs), viz.ConfigGraph(matrix, envs); a != b {
		t.Error("ConfigGraph must be deterministic")
	}
}

// ---------------------------------------------------------------------------
// ParityMatrix
// ---------------------------------------------------------------------------

func TestParityMatrixHeader(t *testing.T) {
	out := viz.ParityMatrix(nil, nil)
	if !strings.HasPrefix(out, "graph LR\n") {
		t.Errorf("ParityMatrix must start with 'graph LR\\n', got: %q", out)
	}
}

func TestParityMatrixContent(t *testing.T) {
	results := []iac.ParityResult{
		{Name: "DB_URL", Missing: []iac.ConfigEnv{iac.ConfigEnvStaging}},
		{Name: "LOG_LEVEL", Divergent: []iac.ConfigEnv{iac.ConfigEnvDev}},
	}
	envs := []iac.ConfigEnv{iac.ConfigEnvDev, iac.ConfigEnvStaging}
	out := viz.ParityMatrix(results, envs)

	for _, want := range []string{
		"DB_URL",
		"Missing",
		"staging",
		"LOG_LEVEL",
		"Divergent",
		"dev",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("ParityMatrix missing %q:\n%s", want, out)
		}
	}
}

func TestParityMatrixEdgeLabels(t *testing.T) {
	results := []iac.ParityResult{
		{Name: "KEY_A", Missing: []iac.ConfigEnv{iac.ConfigEnvProd}},
	}
	envs := []iac.ConfigEnv{iac.ConfigEnvProd}
	out := viz.ParityMatrix(results, envs)

	if !strings.Contains(out, "--Missing-->") {
		t.Errorf("expected '--Missing-->' edge label:\n%s", out)
	}
}

func TestParityMatrixDeterministic(t *testing.T) {
	results := []iac.ParityResult{
		{Name: "Z_KEY", Missing: []iac.ConfigEnv{iac.ConfigEnvDev}},
		{Name: "A_KEY", Divergent: []iac.ConfigEnv{iac.ConfigEnvStaging}},
	}
	envs := []iac.ConfigEnv{iac.ConfigEnvDev, iac.ConfigEnvStaging}
	if a, b := viz.ParityMatrix(results, envs), viz.ParityMatrix(results, envs); a != b {
		t.Error("ParityMatrix must be deterministic")
	}
}

// ---------------------------------------------------------------------------
// DriftDashboard
// ---------------------------------------------------------------------------

func TestDriftDashboardHeader(t *testing.T) {
	out := viz.DriftDashboard(iac.DriftReport{})
	if !strings.HasPrefix(out, "graph TD\n") {
		t.Errorf("DriftDashboard must start with 'graph TD\\n', got: %q", out)
	}
}

func TestDriftDashboardCleanNode(t *testing.T) {
	out := viz.DriftDashboard(iac.DriftReport{})
	if !strings.Contains(out, "Clean") {
		t.Errorf("empty DriftReport must produce a 'Clean' node:\n%s", out)
	}
}

func TestDriftDashboardNonSecretContents(t *testing.T) {
	report := iac.DriftReport{
		Drifts: []iac.Drift{
			{Domain: "infra", Resource: "db", Kind: iac.DriftKindChanged,
				Field: "region", Want: "us-central1", Got: "us-east1"},
			{Domain: "infra", Resource: "ghost", Kind: iac.DriftKindAdded},
		},
	}
	out := viz.DriftDashboard(report)

	for _, want := range []string{
		"db",
		"changed",
		"region",
		"us-central1",
		"us-east1",
		"ghost",
		"added",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("DriftDashboard missing %q:\n%s", want, out)
		}
	}
}

func TestDriftDashboardSecretFieldMasked(t *testing.T) {
	report := iac.DriftReport{
		Drifts: []iac.Drift{
			{Domain: "infra", Resource: "vault", Kind: iac.DriftKindChanged,
				Field: "api_secret", Want: "real-secret", Got: "live-secret"},
		},
	}
	out := viz.DriftDashboard(report)

	if strings.Contains(out, "real-secret") {
		t.Error("Want value MUST NOT appear when field contains 'secret'")
	}
	if strings.Contains(out, "live-secret") {
		t.Error("Got value MUST NOT appear when field contains 'secret'")
	}
	if !strings.Contains(out, "***") {
		t.Error("expected '***' mask for secret field")
	}
}

func TestDriftDashboardPasswordFieldMasked(t *testing.T) {
	report := iac.DriftReport{
		Drifts: []iac.Drift{
			{Domain: "infra", Resource: "db", Kind: iac.DriftKindChanged,
				Field: "db_password", Want: "hunter2", Got: "letmein"},
		},
	}
	out := viz.DriftDashboard(report)
	if strings.Contains(out, "hunter2") || strings.Contains(out, "letmein") {
		t.Error("password field values MUST NOT appear in DriftDashboard output")
	}
}

func TestDriftDashboardTokenFieldMasked(t *testing.T) {
	report := iac.DriftReport{
		Drifts: []iac.Drift{
			{Domain: "svc", Resource: "auth", Kind: iac.DriftKindChanged,
				Field: "access_token", Want: "tok-old", Got: "tok-new"},
		},
	}
	out := viz.DriftDashboard(report)
	if strings.Contains(out, "tok-old") || strings.Contains(out, "tok-new") {
		t.Error("token field values MUST NOT appear in DriftDashboard output")
	}
}

func TestDriftDashboardDeterministic(t *testing.T) {
	report := iac.DriftReport{
		Drifts: []iac.Drift{
			{Domain: "infra", Resource: "db", Kind: iac.DriftKindChanged,
				Field: "region", Want: "a", Got: "b"},
		},
	}
	if a, b := viz.DriftDashboard(report), viz.DriftDashboard(report); a != b {
		t.Error("DriftDashboard must be deterministic")
	}
}

func TestDriftDashboardRemovedKind(t *testing.T) {
	report := iac.DriftReport{
		Drifts: []iac.Drift{
			{Domain: "infra", Resource: "old-svc", Kind: iac.DriftKindRemoved},
		},
	}
	out := viz.DriftDashboard(report)
	if !strings.Contains(out, "old-svc") {
		t.Error("expected resource name in Removed drift node")
	}
	if !strings.Contains(out, "removed") {
		t.Error("expected kind 'removed' in output")
	}
}
