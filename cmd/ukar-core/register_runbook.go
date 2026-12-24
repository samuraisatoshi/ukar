package main

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"time"

	runbookapp "github.com/samuraisatoshi/ukar/internal/app/runbook"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	runbookhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/runbook"
	inferutil "github.com/samuraisatoshi/ukar/internal/infra/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// logCompleterAdapter adapts inference.LocalInference to runbookapp.LogCompleter.
type logCompleterAdapter struct{ inf inference.LocalInference }

func (a logCompleterAdapter) Complete(ctx context.Context, prompt string) (string, error) {
	return a.inf.Complete(ctx, inference.CompletionRequest{Prompt: prompt})
}

// registerRunbook wires the runbook.* tools (EP-116): a human-executed,
// workspace-scoped registry of command sequences, seeds the built-ins, and wires
// the Ollama (gpt-oss) log summarizer used when recording runs.
func registerRunbook(deps coreDeps, mux *http.ServeMux) {
	store := postgres.NewPgRunbookStore(deps.pool)
	svc := runbookapp.NewService(store, store)

	// Summary inference for each run's step logs: gemma4:31b-cloud (ACVC-elected,
	// CD-SUMMARIZER-ACVC-MODELSEL) with a RUNTIME fallback to the Claude CLI
	// (Haiku) when Ollama is unreachable (local AND cloud). If neither backend is
	// available the summary degrades to a pointer at the log path — SummarizeLog
	// never fails the run.
	summarizer := inferutil.SelectSummarizer(deps.logger)
	retentionDays := 3
	if v := os.Getenv("RUNBOOK_RETENTION_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			retentionDays = n
		}
	}
	svc = svc.WithSummarizer(logCompleterAdapter{inf: summarizer}, runbookapp.DefaultSummarizeOpts()).
		WithLogger(deps.logger).WithRetentionDays(retentionDays)

	// W3 (CD-DEPLOY-RUNBOOK-EXECUTOR): deployment runs feed the deploy
	// pipeline FSM + gates automatically. Repos are built per-record inside
	// the adapter, scoped to the run's workspace.
	sink := &deployRunIngestAdapter{runbooks: svc, pool: deps.pool, clock: deps.clock}
	runbookhttp.NewRunbookHandlers(svc).WithBootWorkspaceID(deps.workspaceID).WithDeploymentRunSink(sink).Register(mux)

	// Seed built-in runbooks (idempotent upsert). Non-fatal.
	if deps.workspaceID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := svc.SeedBuiltins(ctx, deps.workspaceID); err != nil {
			deps.logger.Warn("runbook seed failed", "err", err)
		}
	}
}
