// Command ukar-migrate-workspaces discovers UKAR/UKAR workspace directories
// under a root path and registers them in the UKAR Postgres database.
//
// Usage:
//
//	go run ./cmd/ukar-migrate-workspaces/... [flags]
//
// Flags:
//
//	--root PATH     Root directory to scan recursively (required)
//	--dry-run       Preview discoveries without writing to Postgres (default: false)
//
// Configuration:
//
//	UKAR_PG_DSN  Postgres connection string (default: postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable)
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"regexp"

	"github.com/jackc/pgx/v5/pgxpool"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func main() {
	root := flag.String("root", "", "Root directory to scan recursively (required)")
	dryRun := flag.Bool("dry-run", false, "Preview without writing to Postgres")
	flag.Parse()

	if *root == "" {
		fmt.Fprintln(os.Stderr, "error: --root is required")
		flag.Usage()
		os.Exit(1)
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg := postgres.ConfigFromEnv()

	mode := "LIVE"
	if *dryRun {
		mode = "DRY-RUN"
	}
	logger.Info("ukar-migrate-workspaces",
		"mode", mode,
		"root", *root,
		"pg", maskDSN(cfg.DSN),
	)

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, cfg.DSN)
	if err != nil {
		logger.Error("connect postgres", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	wsRepo := postgres.NewPgWorkspaceRepo(pool)
	svc := appworkspace.NewWorkspaceMigrateService(wsRepo, wsRepo)

	report, err := svc.WalkAndRegister(ctx, appworkspace.MigrateOptions{
		Root:   *root,
		DryRun: *dryRun,
	})
	if err != nil {
		logger.Error("migration failed", "err", err)
		os.Exit(1)
	}

	out, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(out))

	if len(report.Failures) > 0 {
		logger.Warn("completed with failures", "count", len(report.Failures))
		os.Exit(2)
	}
	if *dryRun {
		logger.Info("dry-run complete — no data written")
	} else {
		logger.Info("migration committed",
			"registered", report.Registered,
			"updated", report.Updated,
			"links", report.LinksAdded,
		)
	}
}

var dsnPwdRE = regexp.MustCompile(`(://[^:]+:)[^@]+(@)`)

func maskDSN(dsn string) string {
	return dsnPwdRE.ReplaceAllString(dsn, "${1}***${2}")
}
