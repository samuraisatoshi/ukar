package postgres

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/remotedb"
)

func TestUpsertDBEnvPreservesOtherVarsAndMode0600(t *testing.T) {
	envPath := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(envPath, []byte("# existing\nOPENROUTER_API_KEY=keep-me\nUKAR_PG_DSN=old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		Provider:   remotedb.ProviderNeon,
		DSN:        "postgres://u:secret@ep-demo-pooler.aws.neon.tech:5432/neondb?sslmode=require",
		DirectDSN:  "postgres://u:secret@ep-demo.aws.neon.tech:5432/neondb?sslmode=require",
		MaxConns:   6,
		SearchPath: "public,extensions",
	}
	if err := UpsertDBEnv(envPath, cfg); err != nil {
		t.Fatalf("UpsertDBEnv: %v", err)
	}
	fi, err := os.Stat(envPath)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 perm, got %o", fi.Mode().Perm())
	}
	raw, _ := os.ReadFile(envPath)
	s := string(raw)
	if !strings.Contains(s, "OPENROUTER_API_KEY=keep-me") {
		t.Fatal("existing unrelated env var was lost")
	}
	if strings.Contains(s, "UKAR_PG_DSN=old") || !strings.Contains(s, "UKAR_PG_PROVIDER=neon") || !strings.Contains(s, "UKAR_PG_MAX_CONNS=6") {
		t.Fatalf("unexpected env content:\n%s", s)
	}
}

func TestInspectDBConfigRedactsSecrets(t *testing.T) {
	rep := InspectDBConfig(context.Background(), Config{
		Provider: remotedb.ProviderSupabase,
		DSN:      "postgres://postgres.proj:mySecretPw@aws-0-sa-east-1.pooler.supabase.com:6543/postgres?sslmode=require",
	}, false)
	if rep.Valid || len(rep.Issues) == 0 {
		t.Fatalf("expected migration guard issue for :6543 without DirectDSN, got %+v", rep)
	}
	for _, issue := range rep.Issues {
		if strings.Contains(issue, "mySecretPw") {
			t.Fatalf("secret leaked in inspect issue: %s", issue)
		}
	}
}
