package postgres

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	recovSQLStateFeatureNotSupported = "0A000"
	recovSQLStateUndefinedFile       = "58P01"
)

// recovResetBelowFirst clears a recorded version that precedes the first migration.
// Such a version cannot be legitimate and makes every later Up() fail.
func recovResetBelowFirst(m *migrate.Migrate, src source.Driver) error {
	version, dirty, err := m.Version()
	if errors.Is(err, migrate.ErrNilVersion) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("postgres: migrate read current version: %w", err)
	}
	if dirty {
		return nil
	}
	first, err := src.First()
	if err != nil {
		return fmt.Errorf("postgres: migrations first version: %w", err)
	}
	if version >= first {
		return nil
	}
	slog.Warn("postgres: schema_migrations records a version below the first migration — resetting to empty",
		"recorded_version", version, "first_migration", first)
	if err := m.Force(database.NilVersion); err != nil {
		return fmt.Errorf("postgres: migrate reset version %d to empty: %w", version, err)
	}
	return nil
}

// recovPriorVersion returns the version to force after a dirty run at dirtyVersion:
// the previous source version, or database.NilVersion when none was applied before it.
func recovPriorVersion(src source.Driver, dirtyVersion int) (int, error) {
	first, err := src.First()
	if err != nil {
		return 0, fmt.Errorf("postgres: migrations first version: %w", err)
	}
	if dirtyVersion <= int(first) {
		return database.NilVersion, nil
	}
	prev, err := src.Prev(uint(dirtyVersion))
	if err != nil {
		return 0, fmt.Errorf("postgres: dirty version %d has no prior migration in this binary's source: %w", dirtyVersion, err)
	}
	return int(prev), nil
}

// recovExplainUpError adds a remediation hint when Up failed because the vector
// extension cannot be created on this server; any other error is returned as is.
func recovExplainUpError(err error) error {
	pgErr := recovPgError(err)
	if pgErr == nil || !strings.Contains(strings.ToLower(pgErr.Message), "vector") {
		return err
	}
	if pgErr.Code != recovSQLStateFeatureNotSupported && pgErr.Code != recovSQLStateUndefinedFile {
		return err
	}
	return fmt.Errorf("the pgvector extension (\"vector\") is not available on this PostgreSQL server: "+
		"install pgvector for this server's major version, then restart: %w", err)
}

// recovPgError reaches the pgconn error behind golang-migrate's database.Error,
// which carries it in OrigErr without implementing Unwrap.
func recovPgError(err error) *pgconn.PgError {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr
	}
	var dbVal database.Error
	if errors.As(err, &dbVal) && errors.As(dbVal.OrigErr, &pgErr) {
		return pgErr
	}
	var dbPtr *database.Error
	if errors.As(err, &dbPtr) && dbPtr != nil && errors.As(dbPtr.OrigErr, &pgErr) {
		return pgErr
	}
	return nil
}
