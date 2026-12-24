package iac

import (
	"errors"
	"testing"
)

// ---- enum Valid() tests -------------------------------------------------------

func TestConfigEnvValid(t *testing.T) {
	// ConfigEnv is an alias for shared.Env, an OPEN enum (CD-1030): any
	// non-empty, non-whitespace string is a valid environment — custom
	// workspace envs (sandbox-xyz, qa2, ...) must not require a code change.
	// Only the empty string is rejected.
	cases := []struct {
		env  ConfigEnv
		want bool
	}{
		{ConfigEnvDev, true},
		{ConfigEnvStaging, true},
		{ConfigEnvProd, true},
		{"custom-sandbox", true},
		{"", false},
	}
	for _, tc := range cases {
		if got := tc.env.Valid(); got != tc.want {
			t.Errorf("ConfigEnv(%q).Valid() = %v, want %v", tc.env, got, tc.want)
		}
	}
}

func TestDomainStatusValid(t *testing.T) {
	cases := []struct {
		s    DomainStatus
		want bool
	}{
		{DomainStatusPlanned, true},
		{DomainStatusApplied, true},
		{DomainStatusDrifted, true},
		{DomainStatusFailed, true},
		{"unknown", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := tc.s.Valid(); got != tc.want {
			t.Errorf("DomainStatus(%q).Valid() = %v, want %v", tc.s, got, tc.want)
		}
	}
}

func TestDriftKindValid(t *testing.T) {
	cases := []struct {
		k    DriftKind
		want bool
	}{
		{DriftKindAdded, true},
		{DriftKindRemoved, true},
		{DriftKindChanged, true},
		{"unknown", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := tc.k.Valid(); got != tc.want {
			t.Errorf("DriftKind(%q).Valid() = %v, want %v", tc.k, got, tc.want)
		}
	}
}

// ---- constructor rejection tests ---------------------------------------------

func TestNewConfigKey_EmptyName(t *testing.T) {
	// Name is validated before the governance-context fields, so context here
	// is irrelevant to the assertion — still supplied non-empty per the
	// mandatory-context contract (EP-... governance fields).
	_, err := NewConfigKey("", ConfigEnvDev, "val", false, "desc", "team-x", "justification")
	if !errors.Is(err, ErrEmptyName) {
		t.Fatalf("expected ErrEmptyName, got %v", err)
	}
}

func TestNewConfigKey_InvalidEnv(t *testing.T) {
	// Env is an open enum (CD-1030): only the empty string is invalid, custom
	// values like "bad-env" are now legitimate workspace envs.
	_, err := NewConfigKey("KEY", "", "val", false, "desc", "team-x", "justification")
	if !errors.Is(err, ErrInvalidEnv) {
		t.Fatalf("expected ErrInvalidEnv, got %v", err)
	}
}

func TestNewConfigKey_Valid(t *testing.T) {
	k, err := NewConfigKey("DB_URL", ConfigEnvProd, "postgres://localhost", false,
		"primary application database connection string", "platform-data", "required for app boot")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if k.Name != "DB_URL" || k.Env != ConfigEnvProd {
		t.Fatalf("unexpected key: %+v", k)
	}
}

func TestNewConfigKey_Secret(t *testing.T) {
	k, err := NewConfigKey("API_SECRET", ConfigEnvStaging, "", true,
		"third-party API secret", "platform-security", "required to call external API")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !k.Secret {
		t.Error("expected Secret=true")
	}
}

func TestNewIaCDomain_EmptyName(t *testing.T) {
	_, err := NewIaCDomain("", nil, nil)
	if !errors.Is(err, ErrEmptyName) {
		t.Fatalf("expected ErrEmptyName, got %v", err)
	}
}

func TestNewIaCDomain_DefaultsToPlanned(t *testing.T) {
	d, err := NewIaCDomain("payments-db", nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Status != DomainStatusPlanned {
		t.Fatalf("expected status %q, got %q", DomainStatusPlanned, d.Status)
	}
}

func TestNewIaCDomain_NilSlicesAreEmpty(t *testing.T) {
	d, err := NewIaCDomain("empty-domain", nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.DependsOn == nil {
		t.Error("DependsOn must be a non-nil empty slice, not nil")
	}
	if d.Resources == nil {
		t.Error("Resources must be a non-nil empty slice, not nil")
	}
}

func TestNewIaCDomain_DefensiveCopy(t *testing.T) {
	deps := []string{"dep-a"}
	attrs := map[string]string{"region": "us-central1"}
	res := []Resource{{Kind: "gcp_run", Name: "svc", Attrs: attrs}}

	d, err := NewIaCDomain("my-domain", deps, res)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Mutate originals — domain must not be affected.
	deps[0] = "CHANGED"
	attrs["region"] = "CHANGED"
	res[0].Name = "CHANGED"

	if d.DependsOn[0] != "dep-a" {
		t.Errorf("DependsOn defensive copy failed: got %q", d.DependsOn[0])
	}
	if d.Resources[0].Attrs["region"] != "us-central1" {
		t.Errorf("Resource.Attrs defensive copy failed: got %q", d.Resources[0].Attrs["region"])
	}
	if d.Resources[0].Name != "svc" {
		t.Errorf("Resource.Name defensive copy failed: got %q", d.Resources[0].Name)
	}
}

// ---- DriftReport.Clean() tests -----------------------------------------------

func TestDriftReport_Clean_Nil(t *testing.T) {
	var r DriftReport
	if !r.Clean() {
		t.Error("zero-value DriftReport should be clean")
	}
}

func TestDriftReport_Clean_Empty(t *testing.T) {
	r := DriftReport{Drifts: []Drift{}}
	if !r.Clean() {
		t.Error("DriftReport with empty slice should be clean")
	}
}

func TestDriftReport_Clean_WithDrifts(t *testing.T) {
	r := DriftReport{Drifts: []Drift{
		{
			Domain:   "payments-db",
			Resource: "cloud-run-svc",
			Kind:     DriftKindChanged,
			Field:    "spec.containers[0].image",
			Want:     "gcr.io/my-project/svc:v1",
			Got:      "gcr.io/my-project/svc:v2",
		},
	}}
	if r.Clean() {
		t.Error("DriftReport with drifts should not be clean")
	}
}

// ---- Plan.BillOfMaterials() tests --------------------------------------------

func TestPlan_BillOfMaterials_Empty(t *testing.T) {
	p := Plan{Domain: "my-domain"}
	bom := p.BillOfMaterials()
	if len(bom) != 0 {
		t.Errorf("expected empty BOM, got %v", bom)
	}
}

func TestPlan_BillOfMaterials_Counts(t *testing.T) {
	p := Plan{
		Domain: "infra",
		Adds: []Resource{
			{Kind: "gcp_run", Name: "svc-a"},
			{Kind: "gcp_run", Name: "svc-b"},
		},
		Changes: []Resource{
			{Kind: "gcp_pubsub_topic", Name: "topic-a"},
		},
		Deletes: []Resource{
			{Kind: "gcp_run", Name: "svc-old"},
		},
	}
	bom := p.BillOfMaterials()
	if bom["gcp_run"] != 3 {
		t.Errorf("expected gcp_run=3, got %d", bom["gcp_run"])
	}
	if bom["gcp_pubsub_topic"] != 1 {
		t.Errorf("expected gcp_pubsub_topic=1, got %d", bom["gcp_pubsub_topic"])
	}
}

// ---- parity helper (ConfigMatrix coverage) -----------------------------------

// checkParity is a pure helper that produces ParityResult entries for every
// config key name that is absent in at least one of the target environments.
// It is kept inside the test file as it is a domain-logic utility exercised
// by the parity tests; the application layer will compose its own version via
// the ConfigRepo port.
func checkParity(matrix ConfigMatrix, envs []ConfigEnv) []ParityResult {
	var out []ParityResult
	for name, byEnv := range matrix {
		var missing []ConfigEnv
		for _, env := range envs {
			if _, ok := byEnv[env]; !ok {
				missing = append(missing, env)
			}
		}
		if len(missing) > 0 {
			out = append(out, ParityResult{Name: name, Missing: missing})
		}
	}
	return out
}

func TestConfigMatrix_Parity_NoGaps(t *testing.T) {
	allEnvs := []ConfigEnv{ConfigEnvDev, ConfigEnvStaging, ConfigEnvProd}
	matrix := ConfigMatrix{
		"DB_URL": {
			ConfigEnvDev:     ConfigKey{Name: "DB_URL", Env: ConfigEnvDev, Value: "dev-db"},
			ConfigEnvStaging: ConfigKey{Name: "DB_URL", Env: ConfigEnvStaging, Value: "stg-db"},
			ConfigEnvProd:    ConfigKey{Name: "DB_URL", Env: ConfigEnvProd, Value: "prod-db"},
		},
	}
	results := checkParity(matrix, allEnvs)
	if len(results) != 0 {
		t.Errorf("expected no parity gaps, got %v", results)
	}
}

func TestConfigMatrix_Parity_MissingEnv(t *testing.T) {
	allEnvs := []ConfigEnv{ConfigEnvDev, ConfigEnvStaging, ConfigEnvProd}
	matrix := ConfigMatrix{
		"DB_URL": {
			ConfigEnvDev:  ConfigKey{Name: "DB_URL", Env: ConfigEnvDev, Value: "dev-url"},
			ConfigEnvProd: ConfigKey{Name: "DB_URL", Env: ConfigEnvProd, Value: "prod-url"},
		},
		"API_KEY": {
			ConfigEnvDev: ConfigKey{Name: "API_KEY", Env: ConfigEnvDev, Value: "dev-key"},
		},
	}

	results := checkParity(matrix, allEnvs)
	if len(results) == 0 {
		t.Fatal("expected parity violations, got none")
	}

	gaps := make(map[string][]ConfigEnv)
	for _, pr := range results {
		gaps[pr.Name] = pr.Missing
	}

	dbMissing, ok := gaps["DB_URL"]
	if !ok {
		t.Error("expected DB_URL to have parity gap")
	} else if len(dbMissing) != 1 || dbMissing[0] != ConfigEnvStaging {
		t.Errorf("DB_URL should be missing staging only, got %v", dbMissing)
	}

	apiMissing, ok := gaps["API_KEY"]
	if !ok {
		t.Error("expected API_KEY to have parity gaps")
	} else if len(apiMissing) != 2 {
		t.Errorf("API_KEY should be missing 2 envs, got %v", apiMissing)
	}
}
