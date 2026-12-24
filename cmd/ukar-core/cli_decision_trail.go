package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	appctx "github.com/samuraisatoshi/ukar/internal/app/context"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func runDecisionTrail(args []string) int {
	fs := flag.NewFlagSet("decision-trail", flag.ContinueOnError)
	ws := fs.String("workspace", "ukar", "Workspace ID")
	sid := fs.String("session", "", "Session ID (defaults to active or latest)")
	raw := fs.Bool("raw", false, "Print raw TSV instead of JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	bootstrapGlobalConfig()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pgCfg := postgres.ConfigFromEnv()
	pool, err := postgres.NewPool(ctx, pgCfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "postgres connect failed: %v\n", err)
		return 1
	}
	defer pool.Close()

	trail, err := appctx.DecisionTrail(
		ctx,
		postgres.NewPgSessionRepo(pool),
		postgres.NewPgCheckpointRepo(pool),
		postgres.NewPgNoteRepo(pool),
		*ws,
		*sid,
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "decision-trail failed: %v\n", err)
		return 1
	}
	if *raw {
		if _, err := fmt.Fprint(os.Stdout, trail.TSV); err != nil {
			fmt.Fprintf(os.Stderr, "write failed: %v\n", err)
			return 1
		}
		return 0
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(trail); err != nil {
		fmt.Fprintf(os.Stderr, "encode failed: %v\n", err)
		return 1
	}
	return 0
}
