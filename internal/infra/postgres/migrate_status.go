package postgres

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strconv"

	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
)

const statMigrationsTable = "schema_migrations"

// MigrationStatus is a read-only snapshot of the migration bookkeeping
// compared with the migrations embedded in this binary.
type MigrationStatus struct {
	version              int64
	dirty                bool
	nothingApplied       bool
	versionKnownToSource bool
	latestSourceVersion  uint64
}

// NewMigrationStatus builds a MigrationStatus from already-resolved facts.
func NewMigrationStatus(version int64, dirty, nothingApplied, known bool, latest uint64) MigrationStatus {
	return MigrationStatus{
		version:              version,
		dirty:                dirty,
		nothingApplied:       nothingApplied,
		versionKnownToSource: known,
		latestSourceVersion:  latest,
	}
}

// Version is the applied version; meaningless when NothingApplied is true.
func (s MigrationStatus) Version() int64 { return s.version }

// Dirty reports whether the bookkeeping row is flagged as mid-migration.
func (s MigrationStatus) Dirty() bool { return s.dirty }

// NothingApplied reports that no version is recorded at all.
func (s MigrationStatus) NothingApplied() bool { return s.nothingApplied }

// VersionKnownToSource reports that the applied version has a migration file.
func (s MigrationStatus) VersionKnownToSource() bool { return s.versionKnownToSource }

// LatestSourceVersion is the highest embedded migration version.
func (s MigrationStatus) LatestSourceVersion() uint64 { return s.latestSourceVersion }

// Line renders the stable machine-readable form parsed by the installer:
// version=<n|none> dirty=<bool> latest=<n> known=<bool>
func (s MigrationStatus) Line() string {
	version := "none"
	if !s.nothingApplied {
		version = strconv.FormatInt(s.version, 10)
	}
	return fmt.Sprintf("version=%s dirty=%t latest=%d known=%t",
		version, s.dirty, s.latestSourceVersion, s.versionKnownToSource)
}

// ReadMigrationStatus reads the applied version inside a READ ONLY transaction; it never
// opens the migrate driver, whose Open creates schema_migrations when absent.
func ReadMigrationStatus(ctx context.Context, dsn string) (MigrationStatus, error) {
	sourceVersions, latest, err := statSourceVersions()
	if err != nil {
		return MigrationStatus{}, err
	}
	version, dirty, applied, err := statReadApplied(ctx, dsn)
	if err != nil {
		return MigrationStatus{}, err
	}
	if !applied {
		return NewMigrationStatus(0, dirty, true, true, latest), nil
	}
	_, known := sourceVersions[uint64(version)]
	return NewMigrationStatus(version, dirty, false, known, latest), nil
}

// statSourceVersions walks the embedded migrations in the order the runner
// would, returning the set of versions and the highest one.
func statSourceVersions() (map[uint64]struct{}, uint64, error) {
	src, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return nil, 0, fmt.Errorf("postgres: migrations source: %w", err)
	}
	defer src.Close()

	first, err := src.First()
	if err != nil {
		return nil, 0, fmt.Errorf("postgres: embedded migrations are empty: %w", err)
	}
	latest := uint64(first)
	versions := map[uint64]struct{}{latest: {}}
	for {
		next, err := src.Next(uint(latest))
		if errors.Is(err, fs.ErrNotExist) {
			return versions, latest, nil
		}
		if err != nil {
			return nil, 0, fmt.Errorf("postgres: walk migrations after %d: %w", latest, err)
		}
		latest = uint64(next)
		versions[latest] = struct{}{}
	}
}

// statReadApplied reads the single bookkeeping row. A missing table or empty
// table, or the nil version -1, means nothing is applied.
func statReadApplied(ctx context.Context, dsn string) (version int64, dirty, applied bool, err error) {
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return 0, false, false, fmt.Errorf("postgres: status connect: %w", err)
	}
	defer conn.Close(ctx)

	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return 0, false, false, fmt.Errorf("postgres: status begin read-only tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var tableExists bool
	if err := tx.QueryRow(ctx,
		`SELECT to_regclass(quote_ident(current_schema()) || '.' || quote_ident($1)) IS NOT NULL`,
		statMigrationsTable).Scan(&tableExists); err != nil {
		return 0, false, false, fmt.Errorf("postgres: status probe %s: %w", statMigrationsTable, err)
	}
	if !tableExists {
		return 0, false, false, nil
	}

	err = tx.QueryRow(ctx, `SELECT version, dirty FROM `+statMigrationsTable+` LIMIT 1`).Scan(&version, &dirty)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return 0, false, false, nil
	case err != nil:
		return 0, false, false, fmt.Errorf("postgres: status read %s: %w", statMigrationsTable, err)
	case version < 0:
		return 0, dirty, false, nil
	}
	return version, dirty, true, nil
}
