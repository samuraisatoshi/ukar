package depapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// preflight_gate.go — CD-DEPLOY-PREFLIGHT-CLOUD W2-03. The deploy.preflight
// outcome becomes the canonical `preflight` gate of the pipeline: a fail
// blocks Promote (ErrGateBlocked) until a green re-run updates the gate or an
// operator skips it with an audited justification (deploy_gate-skip).

// PreflightGateName is the canonical gate name recorded by deploy.preflight.
const PreflightGateName = "preflight"

// RecordPreflight upserts the canonical `preflight` gate at the preflight
// stage already RESOLVED: ok→passed, !ok→failed. Single write — no transient
// pending state (review Minor: an Open+resolve pair leaves a window where a
// concurrent Blocking() sees a blocking pending gate). Re-running preflight
// updates the SAME gate — a previous fail is cleared by a green re-run, never
// by silence.
func (s *GateService) RecordPreflight(ctx context.Context, pipelineID string, ok bool, evidence string) (deploy.Gate, error) {
	g, err := deploy.NewGate(pipelineID, deploy.StagePreflight, PreflightGateName)
	if err != nil {
		return deploy.Gate{}, err
	}
	g.Status = deploy.GateStatusFailed
	if ok {
		g.Status = deploy.GateStatusPassed
	}
	g.Evidence = evidence
	g.ResolvedAt = s.clock.Now()
	if err := s.ports.Gates.SaveGate(ctx, g); err != nil {
		return deploy.Gate{}, err
	}
	return g, nil
}
