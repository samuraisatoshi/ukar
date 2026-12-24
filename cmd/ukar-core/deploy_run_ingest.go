package main

import (
	"context"
	"fmt"
	"strings"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	runbookapp "github.com/samuraisatoshi/ukar/internal/app/runbook"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// deploy_run_ingest.go — composition-root adapter for CD-DEPLOY-RUNBOOK-EXECUTOR
// (W3). Classifies recorded runbook runs and feeds DEPLOYMENT runs into the
// deploy pipeline FSM + gates via depapp.RunIngestService. The core never
// executes runbooks — it only ingests the audit the human-driven ukar-cli posts.

type deployRunIngestAdapter struct {
	runbooks *runbookapp.Service
	pool     *pgxpool.Pool
	clock    systemClock
}

func (a *deployRunIngestAdapter) IngestDeploymentRun(ctx context.Context, workspaceID string, rec runbook.RunRecord) error {
	rb, err := a.runbooks.Show(ctx, workspaceID, rec.RunbookID)
	if err != nil {
		// Sem runbook não há como classificar — erro nominal no response do
		// run-record (nunca silencioso), audit já preservado pelo handler.
		return fmt.Errorf("run-ingest: runbook %q: %w", rec.RunbookID, err)
	}
	if rb.Type != runbook.TypeDeployment {
		return nil
	}
	service, env, ok := parseDeployRunbookID(rec.RunbookID)
	if !ok {
		return fmt.Errorf("run-ingest: runbook deployment %q does not match the pattern deploy-<service>-<env>", rec.RunbookID)
	}

	outcome := depapp.RunOutcome{RunID: rec.ID, Succeeded: rec.Status == runbook.RunSucceeded}
	if !outcome.Succeeded {
		for _, st := range rec.Steps {
			if st.Status == "failed" {
				outcome.FailedStepDetail = fmt.Sprintf("step %d (%s) exit=%d %s", st.Index, st.Target, st.ExitCode, st.Detail)
				outcome.FailedStepLog = st.LogPath
				break
			}
		}
	}

	ingest := depapp.NewRunIngestService(
		postgres.NewPgDeployPipelineRepo(a.pool, workspaceID),
		postgres.NewPgDeployGateRepo(a.pool),
		a.clock,
	)
	_, err = ingest.IngestRun(ctx, "rb-"+rec.RunbookID, service, fmt.Sprintf("v%d", rb.Version), deploy.Env(env), outcome)
	return err
}

// parseDeployRunbookID splits deploy-<service>-<env>; env is the LAST segment
// and must be a known deploy env (service names may contain hyphens).
func parseDeployRunbookID(id string) (service, env string, ok bool) {
	rest, found := strings.CutPrefix(id, "deploy-")
	if !found {
		return "", "", false
	}
	i := strings.LastIndexByte(rest, '-')
	if i <= 0 || i == len(rest)-1 {
		return "", "", false
	}
	service, env = rest[:i], rest[i+1:]
	switch deploy.Env(env) {
	case deploy.EnvDev, deploy.EnvQA, deploy.EnvStaging, deploy.EnvProd:
		return service, env, true
	}
	return "", "", false
}
