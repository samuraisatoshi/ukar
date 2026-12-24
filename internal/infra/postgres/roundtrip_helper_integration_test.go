//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres/pgtest"
)

// finishDownUpRoundTrip brings the schema from wherever a down/up round trip
// left it (an old version) back to the latest shipped migration, and proves it
// got there. The repositories under test read with today's columns, so reading
// them at an old schema fails on columns that later migrations added
// (CD-TEST-DOWNUP-ROUNDTRIP-STALE-SCHEMA).
func finishDownUpRoundTrip(t *testing.T, dsn string) {
	t.Helper()
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("migrate forward to latest after down/up: %v", err)
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect to verify the schema version: %v", err)
	}
	defer conn.Close(ctx)

	var version uint64
	var dirty bool
	if err := conn.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations`).Scan(&version, &dirty); err != nil {
		t.Fatalf("read schema_migrations after migrating forward: %v", err)
	}
	if latest := pgtest.LatestUpVersion(t, "migrations"); dirty || version != latest {
		t.Fatalf("schema after down/up is at version=%d dirty=%v, want %d/false", version, dirty, latest)
	}
}
