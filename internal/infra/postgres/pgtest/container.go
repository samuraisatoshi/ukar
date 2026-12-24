//go:build integration

package pgtest

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

const image = "pgvector/pgvector:pg16"

// StartPgvector starts an empty database and returns its DSN. A missing
// container runtime fails the test; it is never skipped.
func StartPgvector(t testing.TB) string {
	t.Helper()
	t.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")
	ctx := context.Background()

	ctr, err := tcpostgres.Run(ctx, image,
		tcpostgres.WithDatabase("ukar"),
		tcpostgres.WithUsername("ukar"),
		tcpostgres.WithPassword("ukar"),
		testcontainers.WithWaitStrategy(
			wait.ForListeningPort("5432/tcp").WithStartupTimeout(120*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("pgtest: cannot start %s (a container runtime is required; this test does not skip): %v", image, err)
	}
	t.Cleanup(func() { _ = ctr.Terminate(context.Background()) })

	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("pgtest: connection string: %v", err)
	}
	return dsn
}

// Exec runs one statement against dsn, for arranging a schema_migrations state.
func Exec(t testing.TB, dsn, sql string, args ...any) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("pgtest: connect: %v", err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("pgtest: exec %q: %v", sql, err)
	}
}

// Snapshot renders every user table, column and index plus every schema_migrations
// row, so two snapshots are equal only when nothing observable changed.
func Snapshot(t testing.TB, dsn string) string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("pgtest: connect: %v", err)
	}
	defer conn.Close(ctx)

	user := `NOT IN ('pg_catalog','information_schema')`
	queries := []struct{ label, sql string }{
		{"table", `SELECT table_schema||'.'||table_name||' '||table_type FROM information_schema.tables WHERE table_schema ` + user + ` ORDER BY 1`},
		{"column", `SELECT table_schema||'.'||table_name||'.'||column_name||' '||data_type FROM information_schema.columns WHERE table_schema ` + user + ` ORDER BY 1`},
		{"index", `SELECT schemaname||'.'||indexname||' '||indexdef FROM pg_indexes WHERE schemaname ` + user + ` ORDER BY 1`},
	}
	var out strings.Builder
	for _, q := range queries {
		rows, err := conn.Query(ctx, q.sql)
		if err != nil {
			t.Fatalf("pgtest: snapshot %s: %v", q.label, err)
		}
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatalf("pgtest: snapshot %s scan: %v", q.label, err)
			}
			out.WriteString(q.label + " " + line + "\n")
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatalf("pgtest: snapshot %s rows: %v", q.label, err)
		}
	}

	var hasTable bool
	if err := conn.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&hasTable); err != nil {
		t.Fatalf("pgtest: snapshot probe schema_migrations: %v", err)
	}
	if !hasTable {
		return out.String()
	}
	rows, err := conn.Query(ctx, `SELECT version::text||' dirty='||dirty::text FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("pgtest: snapshot schema_migrations: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatalf("pgtest: snapshot schema_migrations scan: %v", err)
		}
		out.WriteString("migration_row " + line + "\n")
	}
	return out.String()
}

var upFile = regexp.MustCompile(`^(\d+)_.*\.up\.sql$`)

// LatestUpVersion is the highest NNNN_*.up.sql in dir, read independently of
// the code under test.
func LatestUpVersion(t testing.TB, dir string) uint64 {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("pgtest: read migrations dir %s: %v", filepath.Clean(dir), err)
	}
	var latest uint64
	for _, e := range entries {
		if m := upFile.FindStringSubmatch(e.Name()); m != nil {
			v, err := strconv.ParseUint(m[1], 10, 64)
			if err != nil {
				t.Fatalf("pgtest: bad migration name %s: %v", e.Name(), err)
			}
			latest = max(latest, v)
		}
	}
	if latest == 0 {
		t.Fatalf("pgtest: no *.up.sql found in %s", dir)
	}
	return latest
}
