// Command ukar-migrate manages the embedded Postgres migrations of the
// database at UKAR_PG_DSN: `ukar-migrate up` applies them, `ukar-migrate status` only reports.
package main

import (
	"context"
	"os"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

type pgMigrator struct{}

func (pgMigrator) Up(dsn string) error { return postgres.RunMigrations(dsn) }

func (pgMigrator) Status(ctx context.Context, dsn string) (postgres.MigrationStatus, error) {
	return postgres.ReadMigrationStatus(ctx, dsn)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, deps{
		migrator:      pgMigrator{},
		dsn:           func() string { return postgres.ConfigFromEnv().DSN },
		statusTimeout: defaultStatusTimeout,
	}))
}
