package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func runStackVerify(args []string) int {
	fs := flag.NewFlagSet("stack-verify", flag.ContinueOnError)
	base := fs.String("base", "", "Base git ref (required)")
	head := fs.String("head", "HEAD", "Head git ref")
	ws := fs.String("workspace", "ukar", "Workspace ID")
	dir := fs.String("dir", ".", "Repository directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *base == "" {
		fmt.Fprintln(os.Stderr, "usage: ukar-core stack-verify --base <ref> [--head HEAD] [--workspace ukar] [--dir .]")
		return 2
	}

	bootstrapGlobalConfig()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pgCfg := postgres.ConfigFromEnv()
	pool, err := postgres.NewPool(ctx, pgCfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "postgres connect failed: %v\n", err)
		return 1
	}
	defer pool.Close()

	svc := kbapp.NewStackVerdictService(postgres.NewPgStackVerdictRepo(pool), nil)
	eval, err := svc.VerifyStack(ctx, *ws, *dir, *base, *head)
	if err != nil {
		fmt.Fprintf(os.Stderr, "stack-verify failed: %v\n", err)
		return 1
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(eval); err != nil {
		fmt.Fprintf(os.Stderr, "encode failed: %v\n", err)
		return 1
	}
	if eval.ReadyToLand {
		return 0
	}
	return 2
}
