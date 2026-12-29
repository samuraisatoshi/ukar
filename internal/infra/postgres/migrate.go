package postgres

import (
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/samuraisatoshi/ukar/internal/domain/remotedb"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// migrateURL converts a libpq-style DSN (postgres://...) to the scheme the
// golang-migrate pgx/v5 driver registers under (pgx5://...).
func migrateURL(dsn string) string {
	for _, p := range []string{"postgres://", "postgresql://"} {
		if strings.HasPrefix(dsn, p) {
			return "pgx5://" + strings.TrimPrefix(dsn, p)
		}
	}
	return dsn
}

// RunMigrationsWithConfig selects the migration-safe DSN (preferring DirectDSN and
// refusing transaction poolers without DirectDSN), enforces remote TLS, and applies
// all embedded up migrations with credential masking on every error.
func RunMigrationsWithConfig(cfg Config) error {
	dsn, err := cfg.MigrationDSN()
	if err != nil {
		return fmt.Errorf("postgres: migration config: %s", remotedb.RedactCredentials(err.Error(), cfg.DSN, cfg.DirectDSN))
	}
	if err := RunMigrations(dsn); err != nil {
		return fmt.Errorf("%s", remotedb.RedactCredentials(err.Error(), cfg.DSN, cfg.DirectDSN, dsn))
	}
	return nil
}

// RunMigrations applies all up migrations embedded in the binary. It is a
// no-op when the schema is already current.
//
// A "dirty" schema (migrate.ErrDirty) is self-healed once: every migration
// in this repo is plain transactional DDL/DML (no CREATE INDEX CONCURRENTLY,
// ALTER TYPE ... ADD VALUE, VACUUM or CREATE DATABASE — the only statements
// Postgres can't run inside a transaction), and the pgx/v5 driver runs each
// migration in its own transaction. So a process killed mid-migration always
// leaves the real schema reverted to the pre-migration state by Postgres
// itself — "dirty" is only the schema_migrations bookkeeping row being
// stale, never actual schema corruption (confirmed empirically with the
// 0139 migration incident). Forcing the prior version and retrying Up() once
// is therefore safe specifically for this repo's migration set
// (CD-INSTALLER-MIGRATION-DIRTY-SELFHEAL).
func RunMigrations(dsn string) error {
	src, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("postgres: migrations source: %w", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, migrateURL(dsn))
	if err != nil {
		return fmt.Errorf("postgres: migrate init: %s", remotedb.RedactCredentials(err.Error(), dsn))
	}
	defer m.Close()

	if err := recovResetBelowFirst(m, src); err != nil {
		return fmt.Errorf("%s", remotedb.RedactCredentials(err.Error(), dsn))
	}

	err = m.Up()
	if err == nil || errors.Is(err, migrate.ErrNoChange) {
		return nil
	}

	var dirtyErr migrate.ErrDirty
	if !errors.As(err, &dirtyErr) {
		return fmt.Errorf("postgres: migrate up: %s", remotedb.RedactCredentials(recovExplainUpError(err).Error(), dsn))
	}

	priorVersion, err := recovPriorVersion(src, dirtyErr.Version)
	if err != nil {
		return err
	}
	slog.Warn("postgres: migration left dirty by an interrupted prior run — self-healing",
		"dirty_version", dirtyErr.Version, "forcing_version", priorVersion)

	if forceErr := m.Force(priorVersion); forceErr != nil {
		return fmt.Errorf("postgres: migrate dirty-recovery force(%d): %s", priorVersion, remotedb.RedactCredentials(forceErr.Error(), dsn))
	}

	retryErr := m.Up()
	if retryErr != nil && !errors.Is(retryErr, migrate.ErrNoChange) {
		return fmt.Errorf("postgres: migrate up after dirty-recovery force(%d): %s", priorVersion, remotedb.RedactCredentials(recovExplainUpError(retryErr).Error(), dsn))
	}

	slog.Warn("postgres: dirty-state self-heal succeeded", "schema_now_at_or_past_version", dirtyErr.Version)
	return nil
}

// RunMigrationsToVersion applies migrations up to (and including) the given
// version number, which maps to the numeric prefix of the migration filename
// (e.g. version 57 applies 0057_*.up.sql). Used in integration tests that
// need to seed data against an intermediate schema before applying the next
// migration.
func RunMigrationsToVersion(dsn string, version uint) error {
	src, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("postgres: migrations source: %w", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, migrateURL(dsn))
	if err != nil {
		return fmt.Errorf("postgres: migrate init: %w", err)
	}
	defer m.Close()

	if err := m.Migrate(version); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("postgres: migrate to %d: %w", version, err)
	}
	return nil
}

// RunMigrationsDown rolls back all applied migrations to a clean slate.
// Used in integration tests to verify idempotency (down → up again).
// Returns nil when there is nothing to roll back.
func RunMigrationsDown(dsn string) error {
	src, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("postgres: migrations source: %w", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, migrateURL(dsn))
	if err != nil {
		return fmt.Errorf("postgres: migrate init: %w", err)
	}
	defer m.Close()

	if err := m.Down(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("postgres: migrate down: %w", err)
	}
	return nil
}
