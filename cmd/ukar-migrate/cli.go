package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2

	defaultStatusTimeout = 15 * time.Second
)

const usageText = `usage: ukar-migrate <up|status>
  up      apply every pending migration
  status  print the applied version and change nothing
          output: version=<n|none> dirty=<bool> latest=<n> known=<bool>
`

// migrator is the port the CLI drives; main wires it to the postgres package.
type migrator interface {
	Up(dsn string) error
	Status(ctx context.Context, dsn string) (postgres.MigrationStatus, error)
}

type deps struct {
	migrator      migrator
	dsn           func() string
	statusTimeout time.Duration
}

// run executes one subcommand and returns the process exit code: 0 ok,
// 1 failure, 2 usage. Success output goes to stdout, diagnostics to stderr.
func run(args []string, stdout, stderr io.Writer, d deps) int {
	if len(args) != 1 {
		fmt.Fprintf(stderr, "ukar-migrate: expected exactly one subcommand, got %d arguments\n%s", len(args), usageText)
		return exitUsage
	}
	switch args[0] {
	case "up":
		return runUp(stdout, stderr, d)
	case "status":
		return runStatus(stdout, stderr, d)
	default:
		fmt.Fprintf(stderr, "ukar-migrate: unknown subcommand %q\n%s", args[0], usageText)
		return exitUsage
	}
}

func runUp(stdout, stderr io.Writer, d deps) int {
	if err := d.migrator.Up(d.dsn()); err != nil {
		fmt.Fprintf(stderr, "ukar-migrate: %v\n", err)
		return exitFailure
	}
	fmt.Fprintln(stdout, "ukar-migrate: migrations applied")
	return exitOK
}

func runStatus(stdout, stderr io.Writer, d deps) int {
	ctx, cancel := context.WithTimeout(context.Background(), d.statusTimeout)
	defer cancel()

	status, err := d.migrator.Status(ctx, d.dsn())
	if err != nil {
		fmt.Fprintf(stderr, "ukar-migrate: status: %v\n", err)
		return exitFailure
	}
	fmt.Fprintln(stdout, status.Line())
	return exitOK
}
