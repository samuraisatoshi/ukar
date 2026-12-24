package iacapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

func newConfigSvc() (*ConfigService, *fakeConfigRepo) {
	repo := newFakeConfigRepo()
	svc := NewConfigService(ConfigPorts{Config: repo}, newTestClock())
	return svc, repo
}

// ---------------------------------------------------------------------------
// Upsert
// ---------------------------------------------------------------------------

func TestConfigServiceUpsertPersists(t *testing.T) {
	svc, repo := newConfigSvc()
	ctx := context.Background()

	if err := svc.Upsert(ctx, "DB_URL", iac.ConfigEnvDev, "postgres://dev", false,
		"dev database connection string", "platform-data", "required for app boot"); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	k, err := repo.Get(ctx, "DB_URL", iac.ConfigEnvDev)
	if err != nil {
		t.Fatalf("get after upsert: %v", err)
	}
	if k.Value != "postgres://dev" || k.Secret {
		t.Errorf("unexpected key: %+v", k)
	}
}

func TestConfigServiceUpsertEmptyName(t *testing.T) {
	svc, _ := newConfigSvc()
	ctx := context.Background()
	if err := svc.Upsert(ctx, "", iac.ConfigEnvDev, "x", false,
		"desc", "team-x", "justification"); !errors.Is(err, iac.ErrEmptyName) {
		t.Errorf("want ErrEmptyName, got %v", err)
	}
}

func TestConfigServiceUpsertInvalidEnv(t *testing.T) {
	// Env is an open enum (CD-1030): only the empty string is invalid, custom
	// values like "unknown" are now legitimate workspace envs.
	svc, _ := newConfigSvc()
	ctx := context.Background()
	if err := svc.Upsert(ctx, "KEY", "", "v", false,
		"desc", "team-x", "justification"); !errors.Is(err, iac.ErrInvalidEnv) {
		t.Errorf("want ErrInvalidEnv, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// Matrix
// ---------------------------------------------------------------------------

func TestConfigServiceMatrix(t *testing.T) {
	svc, _ := newConfigSvc()
	ctx := context.Background()

	_ = svc.Upsert(ctx, "DB_URL", iac.ConfigEnvDev, "dev-db", false,
		"dev database connection string", "platform-data", "required for app boot")
	_ = svc.Upsert(ctx, "DB_URL", iac.ConfigEnvStaging, "staging-db", false,
		"staging database connection string", "platform-data", "required for app boot")
	_ = svc.Upsert(ctx, "API_KEY", iac.ConfigEnvDev, "", true,
		"third-party API key", "platform-security", "required to call external API")

	envs := []iac.ConfigEnv{iac.ConfigEnvDev, iac.ConfigEnvStaging}
	matrix, err := svc.Matrix(ctx, envs)
	if err != nil {
		t.Fatalf("matrix: %v", err)
	}
	if len(matrix) != 2 {
		t.Errorf("want 2 names in matrix, got %d", len(matrix))
	}
	if _, ok := matrix["DB_URL"][iac.ConfigEnvDev]; !ok {
		t.Error("DB_URL must be present for dev")
	}
	if _, ok := matrix["DB_URL"][iac.ConfigEnvStaging]; !ok {
		t.Error("DB_URL must be present for staging")
	}
	if _, ok := matrix["API_KEY"][iac.ConfigEnvStaging]; ok {
		t.Error("API_KEY must be absent for staging (never upserted there)")
	}
}

// ---------------------------------------------------------------------------
// ParityCheck — missing
// ---------------------------------------------------------------------------

func TestConfigServiceParityMissing(t *testing.T) {
	svc, _ := newConfigSvc()
	ctx := context.Background()

	// KEY_A exists only in dev → staging is Missing.
	_ = svc.Upsert(ctx, "KEY_A", iac.ConfigEnvDev, "v1", false,
		"test key A", "team-x", "parity test fixture")

	envs := []iac.ConfigEnv{iac.ConfigEnvDev, iac.ConfigEnvStaging}
	results, err := svc.ParityCheck(ctx, envs)
	if err != nil {
		t.Fatalf("parity: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("want 1 parity result, got %d", len(results))
	}
	r := results[0]
	if r.Name != "KEY_A" {
		t.Errorf("unexpected name %q", r.Name)
	}
	if len(r.Missing) != 1 || r.Missing[0] != iac.ConfigEnvStaging {
		t.Errorf("unexpected missing: %v", r.Missing)
	}
	if len(r.Divergent) != 0 {
		t.Errorf("unexpected divergent: %v", r.Divergent)
	}
}

// ---------------------------------------------------------------------------
// ParityCheck — divergent
// ---------------------------------------------------------------------------

func TestConfigServiceParityDivergent(t *testing.T) {
	svc, _ := newConfigSvc()
	ctx := context.Background()

	// KEY_B exists in both envs but with different non-secret values.
	_ = svc.Upsert(ctx, "KEY_B", iac.ConfigEnvDev, "v1", false,
		"test key B", "team-x", "parity test fixture")
	_ = svc.Upsert(ctx, "KEY_B", iac.ConfigEnvStaging, "v2", false,
		"test key B", "team-x", "parity test fixture")

	envs := []iac.ConfigEnv{iac.ConfigEnvDev, iac.ConfigEnvStaging}
	results, err := svc.ParityCheck(ctx, envs)
	if err != nil {
		t.Fatalf("parity: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("want 1 parity result, got %d", len(results))
	}
	r := results[0]
	if len(r.Divergent) != 1 || r.Divergent[0] != iac.ConfigEnvStaging {
		t.Errorf("unexpected divergent: %v", r.Divergent)
	}
	if len(r.Missing) != 0 {
		t.Errorf("unexpected missing: %v", r.Missing)
	}
}

// ---------------------------------------------------------------------------
// ParityCheck — secret keys skip value comparison
// ---------------------------------------------------------------------------

func TestConfigServiceParitySecretSkip(t *testing.T) {
	svc, _ := newConfigSvc()
	ctx := context.Background()

	// SECRET_KEY exists in both envs with DIFFERENT values but is secret → no
	// divergence should be reported (presence only comparison).
	_ = svc.Upsert(ctx, "SECRET_KEY", iac.ConfigEnvDev, "sec1", true,
		"test secret key", "platform-security", "parity test fixture")
	_ = svc.Upsert(ctx, "SECRET_KEY", iac.ConfigEnvStaging, "sec2", true,
		"test secret key", "platform-security", "parity test fixture")

	envs := []iac.ConfigEnv{iac.ConfigEnvDev, iac.ConfigEnvStaging}
	results, err := svc.ParityCheck(ctx, envs)
	if err != nil {
		t.Fatalf("parity: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("secret keys must not report divergence; got %v", results)
	}
}

func TestConfigServiceParityClean(t *testing.T) {
	svc, _ := newConfigSvc()
	ctx := context.Background()

	// Same non-secret value in both envs → no violations.
	_ = svc.Upsert(ctx, "LOG_LEVEL", iac.ConfigEnvDev, "info", false,
		"application log verbosity", "team-x", "parity test fixture")
	_ = svc.Upsert(ctx, "LOG_LEVEL", iac.ConfigEnvStaging, "info", false,
		"application log verbosity", "team-x", "parity test fixture")

	envs := []iac.ConfigEnv{iac.ConfigEnvDev, iac.ConfigEnvStaging}
	results, err := svc.ParityCheck(ctx, envs)
	if err != nil {
		t.Fatalf("parity: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("want clean parity, got %v", results)
	}
}

// ---------------------------------------------------------------------------
// Promote
// ---------------------------------------------------------------------------

func TestConfigServicePromoteHappy(t *testing.T) {
	svc, repo := newConfigSvc()
	ctx := context.Background()

	_ = svc.Upsert(ctx, "DB_URL", iac.ConfigEnvDev, "postgres://dev", false,
		"dev database connection string", "platform-data", "required for app boot")

	if err := svc.Promote(ctx, "DB_URL", iac.ConfigEnvDev, iac.ConfigEnvStaging); err != nil {
		t.Fatalf("promote: %v", err)
	}

	k, err := repo.Get(ctx, "DB_URL", iac.ConfigEnvStaging)
	if err != nil {
		t.Fatalf("get promoted key: %v", err)
	}
	if k.Value != "postgres://dev" {
		t.Errorf("promoted value %q, want %q", k.Value, "postgres://dev")
	}
	if k.Env != iac.ConfigEnvStaging {
		t.Errorf("promoted env %q, want staging", k.Env)
	}
}

func TestConfigServicePromoteMissingSource(t *testing.T) {
	svc, _ := newConfigSvc()
	ctx := context.Background()

	err := svc.Promote(ctx, "NONEXISTENT", iac.ConfigEnvDev, iac.ConfigEnvStaging)
	if !errors.Is(err, iac.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// Preflight
// ---------------------------------------------------------------------------

func TestConfigServicePreflightSecretWithPlaintext(t *testing.T) {
	svc, _ := newConfigSvc()
	ctx := context.Background()

	// Secret key stored with non-empty plaintext value → must be flagged.
	_ = svc.Upsert(ctx, "API_SECRET", iac.ConfigEnvDev, "plaintext-oops", true,
		"test secret key", "platform-security", "preflight test fixture")

	problems, err := svc.Preflight(ctx, iac.ConfigEnvDev)
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	if len(problems) != 1 {
		t.Errorf("want 1 problem, got %d: %v", len(problems), problems)
	}
}

func TestConfigServicePreflightClean(t *testing.T) {
	svc, _ := newConfigSvc()
	ctx := context.Background()

	// Secret key with empty value (correct) and non-secret key → no problems.
	_ = svc.Upsert(ctx, "API_SECRET", iac.ConfigEnvDev, "", true,
		"test secret key", "platform-security", "preflight test fixture")
	_ = svc.Upsert(ctx, "LOG_LEVEL", iac.ConfigEnvDev, "info", false,
		"application log verbosity", "team-x", "preflight test fixture")

	problems, err := svc.Preflight(ctx, iac.ConfigEnvDev)
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	if len(problems) != 0 {
		t.Errorf("want clean preflight, got: %v", problems)
	}
}
