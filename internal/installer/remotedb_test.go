package installer

import (
	"strings"
	"testing"
)

func TestRemoteDBBuildEnvAndSkipLocalPostgres(t *testing.T) {
	cfg := Config{
		UKARDir:           "/opt/ukar",
		DBProvider:        "supabase",
		RemotePGDSN:       "postgres://postgres.proj:pw@aws-0-sa-east-1.pooler.supabase.com:5432/postgres?sslmode=require",
		RemotePGDirectDSN: "postgres://postgres.proj:pw@db.proj.supabase.co:5432/postgres?sslmode=require",
		IndexPGDSN:        "postgres://ukar:ukar@localhost:5432/ukar_idx?sslmode=disable",
		SkipLocalPostgres: true,
	}
	env := buildEnvFile(cfg)
	for _, want := range []string{
		"UKAR_PG_PROVIDER=supabase",
		"UKAR_PG_DSN=" + cfg.RemotePGDSN,
		"UKAR_PG_DIRECT_DSN=" + cfg.RemotePGDirectDSN,
		"UKAR_INDEX_PG_DSN=" + cfg.IndexPGDSN,
	} {
		if !strings.Contains(env, want) {
			t.Fatalf("expected %q in env:\n%s", want, env)
		}
	}

	plan := BuildPlan(cfg, &fakeRunner{})
	found := false
	for _, d := range plan {
		if d.Key == DepPostgres {
			found = true
			if !d.Installed {
				t.Fatal("DepPostgres must be marked Installed/skipped when SkipLocalPostgres=true")
			}
		}
	}
	if !found {
		t.Fatal("DepPostgres missing from install plan")
	}
}
