package remotedb

import (
	"errors"
	"strings"
	"testing"
)

func TestPresetsCoverAllProviders(t *testing.T) {
	want := []ProviderID{ProviderLocal, ProviderNeon, ProviderSupabase, ProviderAiven, ProviderRailway, ProviderCustom}
	got := Presets()
	if len(got) != len(want) {
		t.Fatalf("len(Presets())=%d, want %d", len(got), len(want))
	}
	for _, id := range want {
		p, ok := FindPreset(string(id))
		if !ok {
			t.Fatalf("missing preset %q", id)
		}
		if id != ProviderLocal && !p.RequiresTLS {
			t.Fatalf("remote preset %q must require TLS", id)
		}
	}
}

func TestValidateConfigEnforcesRemoteTLS(t *testing.T) {
	if err := ValidateConfig(Config{DSN: "postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable"}); err != nil {
		t.Fatalf("loopback disable must be allowed, got: %v", err)
	}
	if err := ValidateConfig(Config{DSN: "postgres://ukar:secret@ep-demo.aws.neon.tech:5432/neondb?sslmode=disable"}); !errors.Is(err, ErrRemoteTLSRequired) {
		t.Fatalf("expected ErrRemoteTLSRequired, got: %v", err)
	}
	if err := ValidateConfig(Config{DSN: "postgres://ukar:secret@ep-demo.aws.neon.tech:5432/neondb?sslmode=require"}); err != nil {
		t.Fatalf("remote require must pass, got: %v", err)
	}
	if err := ValidateConfig(Config{DSN: "postgres://ukar:secret@localhost:5432/ukar", IndexDSN: "postgres://u:p@remote.db:5432/db?sslmode=disable"}); !errors.Is(err, ErrRemoteTLSRequired) {
		t.Fatalf("expected ErrRemoteTLSRequired for index_dsn, got: %v", err)
	}
}

func TestPoolerInferenceAndMigrationGuard(t *testing.T) {
	supaTx := "postgres://postgres.proj:s3cr3t@aws-0-sa-east-1.pooler.supabase.com:6543/postgres?sslmode=require"
	p, err := ParseDSN(supaTx)
	if err != nil {
		t.Fatalf("ParseDSN supaTx: %v", err)
	}
	if InferPoolerMode(p, "") != PoolerTransaction {
		t.Fatalf("expected transaction pooler for :6543, got %s", InferPoolerMode(p, ""))
	}
	if _, err := MigrationDSN(Config{DSN: supaTx}); !errors.Is(err, ErrTransactionPoolerMigrate) {
		t.Fatalf("expected ErrTransactionPoolerMigrate, got %v", err)
	}
	direct := "postgres://postgres.proj:s3cr3t@aws-0-sa-east-1.pooler.supabase.com:5432/postgres?sslmode=require"
	mig, err := MigrationDSN(Config{DSN: supaTx, DirectDSN: direct})
	if err != nil {
		t.Fatalf("MigrationDSN with DirectDSN: %v", err)
	}
	if !strings.Contains(mig, ":5432/") {
		t.Fatalf("expected direct :5432 migration DSN, got %s", mig)
	}

	neonPool := "postgres://neondb_owner:pw@ep-cool-123-pooler.us-east-2.aws.neon.tech/neondb?sslmode=require"
	np, _ := ParseDSN(neonPool)
	if InferPoolerMode(np, "") != PoolerTransaction {
		t.Fatalf("expected transaction pooler for Neon -pooler host, got %s", InferPoolerMode(np, ""))
	}

	supaSess := "postgres://postgres.proj:pw@aws-0-sa-east-1.pooler.supabase.com:5432/postgres?sslmode=require"
	sp, _ := ParseDSN(supaSess)
	if InferPoolerMode(sp, "") != PoolerSession {
		t.Fatalf("expected session pooler for Supabase :5432, got %s", InferPoolerMode(sp, ""))
	}
}

func TestValidateDeclarativeRejectsInlineSecrets(t *testing.T) {
	if err := ValidateDeclarative(DeclarativeConfig{Provider: "neon", DSNEnv: "UKAR_PG_DSN"}); err != nil {
		t.Fatalf("env-ref declarative config must pass: %v", err)
	}
	if err := ValidateDeclarative(DeclarativeConfig{Provider: "supabase", Password: "literal-password"}); !errors.Is(err, ErrInlineSecretForbidden) {
		t.Fatalf("expected ErrInlineSecretForbidden, got %v", err)
	}
	if err := ValidateDeclarative(DeclarativeConfig{Provider: "supabase", DSN: "postgres://u:p@h/db"}); !errors.Is(err, ErrInlineSecretForbidden) {
		t.Fatalf("expected ErrInlineSecretForbidden for inline DSN, got %v", err)
	}
}

func TestEffectiveModeNormalizeAndRedaction(t *testing.T) {
	raw := "postgres://user:super%21secret@db.example.com:5432/ukar"
	if EffectiveMode(Config{DSN: "postgres://ukar:ukar@localhost:5432/ukar"}) != DBModeLocal {
		t.Fatal("expected local mode")
	}
	if EffectiveMode(Config{DSN: raw}) != DBModeRemoteUnified {
		t.Fatal("expected remote_unified mode")
	}
	if EffectiveMode(Config{DSN: raw, IndexDSN: "postgres://ukar:ukar@localhost:5432/ukar_idx"}) != DBModeRemoteSplit {
		t.Fatal("expected remote_split mode")
	}
	norm, err := NormalizeRuntimeDSN(raw, "")
	if err != nil {
		t.Fatalf("NormalizeRuntimeDSN: %v", err)
	}
	if !strings.Contains(norm, "sslmode=require") || !strings.Contains(norm, "search_path=public%2Cextensions") {
		t.Fatalf("expected sslmode=require and search_path, got %s", norm)
	}
	masked := MaskDSN(raw)
	if strings.Contains(masked, "super") || !strings.Contains(masked, "user:***@") {
		t.Fatalf("unexpected MaskDSN output: %s", masked)
	}
	redacted := RedactCredentials("connect failed for super!secret and super%21secret", raw)
	if strings.Contains(redacted, "super") {
		t.Fatalf("password leaked in redacted error: %s", redacted)
	}
}
