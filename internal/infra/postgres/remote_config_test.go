package postgres

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/samuraisatoshi/ukar/internal/domain/remotedb"
)

func TestConfigFromEnvAndModes(t *testing.T) {
	t.Setenv("UKAR_PG_DSN", "postgres://user:secret@ep-demo-pooler.us-east-2.aws.neon.tech/neondb?sslmode=require")
	t.Setenv("UKAR_PG_DIRECT_DSN", "postgres://user:secret@ep-demo.us-east-2.aws.neon.tech/neondb?sslmode=require")
	t.Setenv("UKAR_PG_PROVIDER", "neon")
	t.Setenv("UKAR_PG_MAX_CONNS", "7")
	t.Setenv("UKAR_INDEX_PG_DSN", "")

	cfg := ConfigFromEnv()
	if cfg.Provider != remotedb.ProviderNeon || cfg.MaxConns != 7 {
		t.Fatalf("unexpected cfg: provider=%q max=%d", cfg.Provider, cfg.MaxConns)
	}
	if !cfg.IsRemote() || cfg.EffectiveMode() != remotedb.DBModeRemoteUnified {
		t.Fatalf("expected remote_unified, got %s", cfg.EffectiveMode())
	}

	t.Setenv("UKAR_INDEX_PG_DSN", "postgres://ukar:ukar@localhost:5432/ukar_idx?sslmode=disable")
	cfgSplit := ConfigFromEnv()
	if !cfgSplit.IsSplitDB() || cfgSplit.EffectiveMode() != remotedb.DBModeRemoteSplit {
		t.Fatalf("expected remote_split, got %s", cfgSplit.EffectiveMode())
	}
}

func TestBuildPoolConfigRemotePoolerAndTLS(t *testing.T) {
	// Reject remote sslmode=disable fail-closed.
	if _, _, err := BuildPoolConfig(Config{
		DSN: "postgres://u:topsecret@remote.example.com:5432/db?sslmode=disable",
	}); err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Fatalf("expected TLS rejection without password leak, got: %v", err)
	}

	// Supavisor transaction pooler (:6543) enables SimpleProtocol, default MaxConns=5, search_path.
	supa := "postgres://postgres.abc:p4ss@aws-0-sa-east-1.pooler.supabase.com:6543/postgres?sslmode=require"
	pc, pm, err := BuildPoolConfig(Config{DSN: supa})
	if err != nil {
		t.Fatalf("BuildPoolConfig supa: %v", err)
	}
	if pm != remotedb.PoolerTransaction {
		t.Fatalf("expected transaction pooler, got %s", pm)
	}
	if pc.ConnConfig.DefaultQueryExecMode != pgx.QueryExecModeSimpleProtocol {
		t.Fatalf("expected SimpleProtocol for transaction pooler, got %v", pc.ConnConfig.DefaultQueryExecMode)
	}
	if pc.MaxConns != remotedb.DefaultRemoteMaxConns {
		t.Fatalf("expected MaxConns=%d, got %d", remotedb.DefaultRemoteMaxConns, pc.MaxConns)
	}
	if pc.ConnConfig.RuntimeParams["search_path"] != remotedb.DefaultRemoteSearchPath {
		t.Fatalf("expected search_path=%q, got %q", remotedb.DefaultRemoteSearchPath, pc.ConnConfig.RuntimeParams["search_path"])
	}

	// Migration refuses transaction pooler without DirectDSN.
	if err := RunMigrationsWithConfig(Config{DSN: supa}); err == nil || strings.Contains(err.Error(), "p4ss") {
		t.Fatalf("expected migration refusal without password leak, got: %v", err)
	}

	// Localhost keeps sslmode=disable and does not force remote SimpleProtocol.
	localCfg, localPM, err := BuildPoolConfig(Config{DSN: defaultDSN})
	if err != nil {
		t.Fatalf("BuildPoolConfig local: %v", err)
	}
	if localPM != remotedb.PoolerDirect {
		t.Fatalf("expected direct pooler for localhost, got %s", localPM)
	}
	if localCfg.ConnConfig.DefaultQueryExecMode == pgx.QueryExecModeSimpleProtocol {
		t.Fatal("localhost direct pooler should keep default query exec mode")
	}
}
