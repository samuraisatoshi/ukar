//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres/pgtest"
)

const statPendingVersion = 4

func statRead(t *testing.T, dsn string) postgres.MigrationStatus {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	status, err := postgres.ReadMigrationStatus(ctx, dsn)
	if err != nil {
		t.Fatalf("ReadMigrationStatus: %v", err)
	}
	return status
}

func statAssertUnchanged(t *testing.T, dsn, before string) {
	t.Helper()
	if after := pgtest.Snapshot(t, dsn); after != before {
		t.Fatalf("ReadMigrationStatus changed the database\n--- before ---\n%s--- after ---\n%s", before, after)
	}
}

func TestReadMigrationStatus_RealDatabaseStates(t *testing.T) {
	dsn := pgtest.StartPgvector(t)
	latest := pgtest.LatestUpVersion(t, "migrations")

	t.Run("fresh database reports nothing applied and creates nothing", func(t *testing.T) {
		before := pgtest.Snapshot(t, dsn)

		status := statRead(t, dsn)

		if !status.NothingApplied() || status.Dirty() || status.LatestSourceVersion() != latest {
			t.Fatalf("status = %s, want none/clean/latest=%d", status.Line(), latest)
		}
		statAssertUnchanged(t, dsn, before)
		if strings.Contains(pgtest.Snapshot(t, dsn), "schema_migrations") {
			t.Fatal("schema_migrations was created by a read-only status call")
		}
	})

	t.Run("pending migrations are reported and not applied", func(t *testing.T) {
		if err := postgres.RunMigrationsToVersion(dsn, statPendingVersion); err != nil {
			t.Fatalf("RunMigrationsToVersion(%d): %v", statPendingVersion, err)
		}
		before := pgtest.Snapshot(t, dsn)

		status := statRead(t, dsn)

		if status.NothingApplied() || status.Dirty() || !status.VersionKnownToSource() ||
			status.Version() != statPendingVersion || status.LatestSourceVersion() != latest {
			t.Fatalf("status = %s, want version=%d dirty=false known=true latest=%d", status.Line(), statPendingVersion, latest)
		}
		statAssertUnchanged(t, dsn, before)
	})

	t.Run("dirty row is reported and left as is", func(t *testing.T) {
		pgtest.Exec(t, dsn, `UPDATE schema_migrations SET dirty = true`)
		before := pgtest.Snapshot(t, dsn)

		status := statRead(t, dsn)

		if !status.Dirty() || status.Version() != statPendingVersion || !status.VersionKnownToSource() {
			t.Fatalf("status = %s, want version=%d dirty=true known=true", status.Line(), statPendingVersion)
		}
		statAssertUnchanged(t, dsn, before)
	})

	t.Run("version 0 clean has no migration file", func(t *testing.T) {
		pgtest.Exec(t, dsn, `UPDATE schema_migrations SET version = 0, dirty = false`)
		before := pgtest.Snapshot(t, dsn)

		status := statRead(t, dsn)

		if status.NothingApplied() || status.Dirty() || status.Version() != 0 || status.VersionKnownToSource() {
			t.Fatalf("status = %s, want version=0 dirty=false known=false", status.Line())
		}
		statAssertUnchanged(t, dsn, before)
	})

	t.Run("version past the latest is unknown to the source", func(t *testing.T) {
		pgtest.Exec(t, dsn, `UPDATE schema_migrations SET version = $1, dirty = false`, int64(latest)+1000)

		status := statRead(t, dsn)

		if status.VersionKnownToSource() || status.Version() != int64(latest)+1000 {
			t.Fatalf("status = %s, want a version past latest to be unknown", status.Line())
		}
	})

	t.Run("nil version row left by a failed first down migration", func(t *testing.T) {
		pgtest.Exec(t, dsn, `UPDATE schema_migrations SET version = -1, dirty = true`)
		before := pgtest.Snapshot(t, dsn)

		status := statRead(t, dsn)

		if !status.NothingApplied() || !status.Dirty() {
			t.Fatalf("status = %s, want none with dirty=true", status.Line())
		}
		statAssertUnchanged(t, dsn, before)
	})

	t.Run("empty schema_migrations table means nothing applied", func(t *testing.T) {
		pgtest.Exec(t, dsn, `DELETE FROM schema_migrations`)
		before := pgtest.Snapshot(t, dsn)

		status := statRead(t, dsn)

		if !status.NothingApplied() || status.Dirty() {
			t.Fatalf("status = %s, want none/clean", status.Line())
		}
		statAssertUnchanged(t, dsn, before)
	})

	t.Run("fully migrated database is current", func(t *testing.T) {
		pgtest.Exec(t, dsn, `INSERT INTO schema_migrations (version, dirty) VALUES ($1, false)`, int64(statPendingVersion))
		if err := postgres.RunMigrations(dsn); err != nil {
			t.Fatalf("RunMigrations: %v", err)
		}
		before := pgtest.Snapshot(t, dsn)

		status := statRead(t, dsn)

		if status.NothingApplied() || status.Dirty() || !status.VersionKnownToSource() ||
			status.Version() != int64(latest) || status.LatestSourceVersion() != latest {
			t.Fatalf("status = %s, want version=%d dirty=false latest=%d known=true", status.Line(), latest, latest)
		}
		statAssertUnchanged(t, dsn, before)
	})
}

// Negative control: the snapshot must see what opening the migrate driver does, or "unchanged" proves nothing.
func TestMigrateDriverVersion_CreatesTheBookkeepingTable_NegativeControl(t *testing.T) {
	dsn := pgtest.StartPgvector(t)
	if strings.Contains(pgtest.Snapshot(t, dsn), "schema_migrations") {
		t.Fatal("fresh database already has schema_migrations")
	}
	src, err := iofs.New(fstest.MapFS{"migrations/0001_x.up.sql": {Data: []byte("SELECT 1;")}}, "migrations")
	if err != nil {
		t.Fatalf("iofs source: %v", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, "pgx5://"+strings.TrimPrefix(dsn, "postgres://"))
	if err != nil {
		t.Fatalf("migrate init: %v", err)
	}
	defer m.Close()

	if _, _, err := m.Version(); !errors.Is(err, migrate.ErrNilVersion) {
		t.Fatalf("Version() err = %v, want ErrNilVersion", err)
	}

	if !strings.Contains(pgtest.Snapshot(t, dsn), "schema_migrations") {
		t.Fatal("expected the migrate driver to create schema_migrations on open; the read-only rationale in migrate_status.go no longer holds")
	}
}
