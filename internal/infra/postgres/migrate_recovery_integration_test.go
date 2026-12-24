//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4/database"
	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

const (
	recovPlainImage    = "postgres:16"
	recovPgvectorImage = "pgvector/pgvector:pg16"
	recovNewerVersion  = 9999
)

// recovStart boots a throwaway server and fails the test when no container runtime exists.
func recovStart(t *testing.T, image string) (string, *pgx.Conn) {
	t.Helper()
	_ = os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")
	ctx := context.Background()

	ctr, err := tcpostgres.Run(ctx, image,
		tcpostgres.WithDatabase("ukar"),
		tcpostgres.WithUsername("ukar"),
		tcpostgres.WithPassword("ukar"),
		testcontainers.WithWaitStrategy(
			wait.ForListeningPort("5432/tcp").WithStartupTimeout(120*time.Second),
		),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("container runtime required to run %s (this test never skips): %v", image, err)
	}
	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(ctx) })
	return dsn, conn
}

// recovLatestVersion returns the highest numeric prefix among the embedded up migrations.
func recovLatestVersion(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("migrations")
	if err != nil {
		t.Fatalf("read migrations dir: %v", err)
	}
	latest := 0
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".up.sql") {
			continue
		}
		n, err := strconv.Atoi(strings.SplitN(e.Name(), "_", 2)[0])
		if err != nil {
			t.Fatalf("migration %q has no numeric prefix: %v", e.Name(), err)
		}
		latest = max(latest, n)
	}
	if latest == 0 {
		t.Fatal("no up migrations found")
	}
	return latest
}

// recovSeed creates schema_migrations by hand and records exactly one version row.
func recovSeed(t *testing.T, conn *pgx.Conn, version int, dirty bool) {
	t.Helper()
	ctx := context.Background()
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS schema_migrations (version bigint NOT NULL PRIMARY KEY, dirty boolean NOT NULL)`,
		`TRUNCATE schema_migrations`,
	}
	for _, s := range stmts {
		if _, err := conn.Exec(ctx, s); err != nil {
			t.Fatalf("seed %q: %v", s, err)
		}
	}
	if _, err := conn.Exec(ctx, `INSERT INTO schema_migrations (version, dirty) VALUES ($1, $2)`, version, dirty); err != nil {
		t.Fatalf("seed version %d dirty=%v: %v", version, dirty, err)
	}
}

// recovRow reads the single schema_migrations row and fails when it is not exactly one.
func recovRow(t *testing.T, conn *pgx.Conn) (int, bool) {
	t.Helper()
	ctx := context.Background()
	var rows int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&rows); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if rows != 1 {
		t.Fatalf("schema_migrations has %d rows, want 1", rows)
	}
	var version int
	var dirty bool
	if err := conn.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations`).Scan(&version, &dirty); err != nil {
		t.Fatalf("read schema_migrations: %v", err)
	}
	return version, dirty
}

func recovAssertRow(t *testing.T, conn *pgx.Conn, wantVersion int, wantDirty bool) {
	t.Helper()
	version, dirty := recovRow(t, conn)
	if version != wantVersion || dirty != wantDirty {
		t.Fatalf("schema_migrations = {%d, dirty=%v}, want {%d, dirty=%v}", version, dirty, wantVersion, wantDirty)
	}
}

// TestMigrateRecovery_NoVectorExtensionNeverWedges: a server without pgvector must keep
// failing with an actionable error, never leaving the bookkeeping at version 0.
func TestMigrateRecovery_NoVectorExtensionNeverWedges(t *testing.T) {
	dsn, conn := recovStart(t, recovPlainImage)

	for run := 1; run <= 3; run++ {
		err := postgres.RunMigrations(dsn)
		if err == nil {
			t.Fatalf("run %d: RunMigrations succeeded on a server without pgvector", run)
		}
		t.Logf("run %d error: %v", run, err)
		msg := err.Error()
		for _, want := range []string{`"vector"`, "pgvector", "install pgvector", "restart"} {
			if !strings.Contains(msg, want) {
				t.Fatalf("run %d: error lacks %q: %v", run, want, err)
			}
		}
		var dbErr database.Error
		if !errors.As(err, &dbErr) {
			t.Fatalf("run %d: original database error not preserved in the chain: %v", run, err)
		}
		if version, _ := recovRow(t, conn); version == 0 {
			t.Fatalf("run %d: schema_migrations wedged at version 0", run)
		}
		recovAssertRow(t, conn, 1, true)
	}
}

// TestMigrateRecovery_RecoversRecordedState: hand-set bookkeeping states recover to the latest schema.
func TestMigrateRecovery_RecoversRecordedState(t *testing.T) {
	cases := []struct {
		name  string
		seed  func(t *testing.T, dsn string, conn *pgx.Conn)
		where string
	}{
		{"zero_clean", func(t *testing.T, _ string, conn *pgx.Conn) { recovSeed(t, conn, 0, false) }, "version 0, clean (wedged by the first-version bug)"},
		{"first_dirty", func(t *testing.T, _ string, conn *pgx.Conn) { recovSeed(t, conn, 1, true) }, "version 1, dirty (first migration interrupted)"},
		{"second_dirty", func(t *testing.T, dsn string, conn *pgx.Conn) {
			if err := postgres.RunMigrationsToVersion(dsn, 1); err != nil {
				t.Fatalf("RunMigrationsToVersion(1): %v", err)
			}
			recovSeed(t, conn, 2, true)
		}, "version 2, dirty (N>1 self-heal keeps working)"},
	}
	latest := recovLatestVersion(t)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn, conn := recovStart(t, recovPgvectorImage)
			tc.seed(t, dsn, conn)

			if err := postgres.RunMigrations(dsn); err != nil {
				t.Fatalf("RunMigrations from %s: %v", tc.where, err)
			}
			recovAssertRow(t, conn, latest, false)

			if err := postgres.RunMigrations(dsn); err != nil {
				t.Fatalf("RunMigrations second run (idempotency): %v", err)
			}
			recovAssertRow(t, conn, latest, false)

			var ext, tables int
			q := `SELECT (SELECT count(*) FROM pg_extension WHERE extname = 'vector'), (SELECT count(*) FROM information_schema.tables WHERE table_name = 'kb_cards')`
			if err := conn.QueryRow(context.Background(), q).Scan(&ext, &tables); err != nil {
				t.Fatalf("verify schema: %v", err)
			}
			if ext != 1 || tables != 1 {
				t.Fatalf("schema incomplete: vector extension=%d kb_cards tables=%d, want 1/1", ext, tables)
			}
		})
	}
}

// TestMigrateRecovery_RefusesVersionNewerThanBinary: a database ahead of this binary must fail
// loudly and keep its bookkeeping row untouched instead of replaying migrations.
func TestMigrateRecovery_RefusesVersionNewerThanBinary(t *testing.T) {
	for _, dirty := range []bool{false, true} {
		name := "clean"
		if dirty {
			name = "dirty"
		}
		t.Run(name, func(t *testing.T) {
			dsn, conn := recovStart(t, recovPgvectorImage)
			recovSeed(t, conn, recovNewerVersion, dirty)

			err := postgres.RunMigrations(dsn)
			if err == nil {
				t.Fatalf("RunMigrations accepted a version newer than the binary")
			}
			if !strings.Contains(err.Error(), strconv.Itoa(recovNewerVersion)) {
				t.Fatalf("error does not name version %d: %v", recovNewerVersion, err)
			}
			recovAssertRow(t, conn, recovNewerVersion, dirty)
		})
	}
}
