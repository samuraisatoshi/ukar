package depapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// run_ingest_service.go — CD-DEPLOY-RUNBOOK-EXECUTOR (EP-DEPLOYMENT-RUNBOOKS
// W3). The deployment-runbook RUN (executed by a human via ukar-cli — the core
// never executes cloud mutations) feeds the deploy pipeline FSM and gates
// automatically through the runbook.run-record the CLI already posts.
//
// Pipeline identity is deterministic: one pipeline per deploy target
// (pipeline_id = "rb-" + runbook_id), so a retry / --from-step re-run lands on
// the SAME pipeline (FSM already allows failed→running).

// RunGateName is the canonical gate recorded from a deployment runbook run.
const RunGateName = "runbook-run"

// RunOutcome is this service's projection of a finished runbook run — exactly
// what ingestion needs (ISP: no dependency on the runbook domain).
type RunOutcome struct {
	RunID string
	// Succeeded is the terminal verdict of the run (aborted counts as failed).
	Succeeded bool
	// FailedStepDetail/FailedStepLog describe the failing step when !Succeeded
	// — LogPath feeds the gate evidence so deploy_log-* can pick it up.
	FailedStepDetail string
	FailedStepLog    string
}

// RunIngestService feeds the pipeline FSM + gates from deployment runbook runs.
type RunIngestService struct {
	pipelines deploy.PipelineRepo
	gates     deploy.GateRepo
	clock     deploy.Clock
}

// NewRunIngestService wires the ingest service.
func NewRunIngestService(pipelines deploy.PipelineRepo, gates deploy.GateRepo, clock deploy.Clock) *RunIngestService {
	return &RunIngestService{pipelines: pipelines, gates: gates, clock: clock}
}

// IngestRun ensures the deterministic pipeline exists and advances it per the
// run outcome, recording the resolved `runbook-run` gate (StageDeploy):
// succeeded→passed, failed→failed with the failing step's log path as
// evidence. A failed run over an already-promoted pipeline records the gate
// but does NOT regress the status — the FSM has no promoted→failed edge;
// rolling back is an operator decision (deploy_pipeline-rollback).
func (s *RunIngestService) IngestRun(ctx context.Context, pipelineID, service, version string, env deploy.Env, run RunOutcome) (deploy.Pipeline, error) {
	p, err := s.pipelines.GetPipeline(ctx, pipelineID)
	if errors.Is(err, deploy.ErrNotFound) {
		p, err = deploy.NewPipeline(pipelineID, service, version, env)
	}
	if err != nil {
		return deploy.Pipeline{}, fmt.Errorf("depapp: ingest run %s: %w", run.RunID, err)
	}
	now := s.clock.Now()

	// Advance to running (pending→running on first run; failed→running on
	// retry). Already running/promoted skips — event application is best
	// effort within the FSM, never a forced transition.
	if p.Status == deploy.PipelineStatusPending || p.Status == deploy.PipelineStatusFailed {
		if err := p.ApplyEvent(deploy.PipelineEvent{Status: deploy.PipelineStatusRunning, Stage: deploy.StageDeploy, At: now}); err != nil {
			return deploy.Pipeline{}, fmt.Errorf("depapp: ingest run %s: to running: %w", run.RunID, err)
		}
	}
	if p.Status == deploy.PipelineStatusRunning {
		target := deploy.PipelineStatusFailed
		stage := deploy.StageDeploy
		if run.Succeeded {
			target = deploy.PipelineStatusPromoted
			stage = deploy.StageVerify
		}
		if err := p.ApplyEvent(deploy.PipelineEvent{Status: target, Stage: stage, At: now}); err != nil {
			return deploy.Pipeline{}, fmt.Errorf("depapp: ingest run %s: to %s: %w", run.RunID, target, err)
		}
	}
	if err := s.pipelines.SavePipeline(ctx, p); err != nil {
		return deploy.Pipeline{}, fmt.Errorf("depapp: ingest run %s: save pipeline: %w", run.RunID, err)
	}

	// Resolved gate, single upsert (same pattern as RecordPreflight — no
	// transient pending window).
	g, err := deploy.NewGate(pipelineID, deploy.StageDeploy, RunGateName)
	if err != nil {
		return deploy.Pipeline{}, fmt.Errorf("depapp: ingest run %s: gate: %w", run.RunID, err)
	}
	if run.Succeeded {
		g.Status = deploy.GateStatusPassed
		g.Evidence = "run " + run.RunID + " succeeded"
	} else {
		g.Status = deploy.GateStatusFailed
		evidence := "run " + run.RunID + " failed"
		if run.FailedStepDetail != "" {
			evidence += ": " + run.FailedStepDetail
		}
		if run.FailedStepLog != "" {
			evidence += " (log: " + run.FailedStepLog + ")"
		}
		g.Evidence = evidence
	}
	g.ResolvedAt = now
	if err := s.gates.SaveGate(ctx, g); err != nil {
		return deploy.Pipeline{}, fmt.Errorf("depapp: ingest run %s: save gate: %w", run.RunID, err)
	}
	return p, nil
}
