package main

// secsurf_baseline.go — ukar-core secsurf-baseline: write the gate baseline of a workspace commit (CD-SECSURF-FIREBASE-PR-GATE).
// It reads the live DB in read-only transactions, runs no migration and saves no report.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"

	secsurfaceapp "github.com/samuraisatoshi/ukar/internal/app/secsurface"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	secsurfaceinfra "github.com/samuraisatoshi/ukar/internal/infra/secsurface"
)

func runSecSurfBaseline(args []string) int {
	if err := secSurfBaseline(context.Background(), args, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "secsurf-baseline:", err)
		return 1
	}
	return 0
}

func secSurfBaseline(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("secsurf-baseline", flag.ContinueOnError)
	ws := fs.String("workspace", "", "workspace id (required)")
	rev := fs.String("rev", "", "full commit id to check (required)")
	out := fs.String("out", "", "file to write; empty writes to stdout")
	report := fs.String("report", "", "optional file for the full JSON report, to review the baseline")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *ws == "" || *rev == "" {
		return errors.New("--workspace and --rev are required")
	}
	bootstrapGlobalConfig()
	pool, err := readOnlyPool(ctx, postgres.ConfigFromEnv().DSN)
	if err != nil {
		return err
	}
	defer pool.Close()
	deps := coreDeps{pool: pool, logger: slog.New(slog.NewTextHandler(os.Stderr, nil)), clock: systemClock{},
		wsRepo: postgres.NewPgWorkspaceRepo(pool), icgStore: postgres.NewPgICGStore(pool), icgPolicyStore: postgres.NewPgICGPolicyStore(pool)}
	svc, err := buildSecSurfCheckWith(deps, discardReports{})
	if err != nil {
		return err
	}
	rep, err := svc.RunReport(ctx, *ws, *rev, "")
	if err != nil {
		return err
	}
	if *report != "" {
		if err := writeJSONFile(*report, rep); err != nil {
			return err
		}
	}
	b, err := secsurfaceapp.BaselineFromReport(rep)
	if err != nil {
		return err
	}
	raw, err := secsurfaceinfra.EncodeBaseline(b)
	if err != nil {
		return err
	}
	if *out == "" {
		_, err = stdout.Write(raw)
		return err
	}
	if err := os.WriteFile(*out, raw, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", *out, err)
	}
	fmt.Fprintf(os.Stderr, "secsurf-baseline: %d entries for %s@%s written to %s\n", len(b.Entries), *ws, rep.Commit, *out)
	return nil
}

// readOnlyPool opens a pool whose every transaction is read only: a write fails with SQLSTATE 25006.
func readOnlyPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("postgres: parse dsn %s: %w", maskDSN(dsn), err)
	}
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("postgres: new read-only pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: ping %s: %w", maskDSN(dsn), err)
	}
	return pool, nil
}

// discardReports keeps no report: the baseline run must not write to the DB.
type discardReports struct{}

func (discardReports) Save(context.Context, secsurface.Report, []byte) error { return nil }

func (discardReports) Get(_ context.Context, key string) ([]byte, bool, error) {
	return nil, false, fmt.Errorf("secsurf-baseline keeps no report: %s", key)
}

func writeJSONFile(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
