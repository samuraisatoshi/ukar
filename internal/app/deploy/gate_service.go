package depapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// GatePorts bundles the ports GateService depends on.
type GatePorts struct {
	Gates deploy.GateRepo
}

// GateService manages deployment gates: opening, resolving (pass/fail/skip),
// listing, and identifying blocking gates. Timestamps come from the injected
// clock — time.Now is never called directly.
type GateService struct {
	ports GatePorts
	clock deploy.Clock
}

// NewGateService wires a GateService with its ports and clock.
func NewGateService(ports GatePorts, clock deploy.Clock) *GateService {
	return &GateService{ports: ports, clock: clock}
}

// Open creates a new Gate in the pending state and persists it.
// Returns deploy.ErrManifestInvalid when stage or name are invalid (domain
// constructor returns this sentinel for invalid gate fields).
func (s *GateService) Open(ctx context.Context, pipelineID string, stage deploy.Stage, name string) (deploy.Gate, error) {
	g, err := deploy.NewGate(pipelineID, stage, name)
	if err != nil {
		return deploy.Gate{}, err
	}
	if err := s.ports.Gates.SaveGate(ctx, g); err != nil {
		return deploy.Gate{}, err
	}
	return g, nil
}

// Pass marks the gate as passed, records evidence, and stamps ResolvedAt from
// the injected clock. Returns deploy.ErrNotFound when the gate does not exist.
func (s *GateService) Pass(ctx context.Context, pipelineID string, stage deploy.Stage, name, evidence string) (deploy.Gate, error) {
	g, err := s.findGate(ctx, pipelineID, stage, name)
	if err != nil {
		return deploy.Gate{}, err
	}
	g.Status = deploy.GateStatusPassed
	g.Evidence = evidence
	g.ResolvedAt = s.clock.Now()
	if err := s.ports.Gates.SaveGate(ctx, g); err != nil {
		return deploy.Gate{}, err
	}
	return g, nil
}

// Fail marks the gate as failed, records evidence, and stamps ResolvedAt.
// A failed gate continues to block promotion until resolved or skipped.
func (s *GateService) Fail(ctx context.Context, pipelineID string, stage deploy.Stage, name, evidence string) (deploy.Gate, error) {
	g, err := s.findGate(ctx, pipelineID, stage, name)
	if err != nil {
		return deploy.Gate{}, err
	}
	g.Status = deploy.GateStatusFailed
	g.Evidence = evidence
	g.ResolvedAt = s.clock.Now()
	if err := s.ports.Gates.SaveGate(ctx, g); err != nil {
		return deploy.Gate{}, err
	}
	return g, nil
}

// Skip marks the gate as skipped with an explicit justification in evidence.
// Skipped gates do not block promotion.
func (s *GateService) Skip(ctx context.Context, pipelineID string, stage deploy.Stage, name, evidence string) (deploy.Gate, error) {
	g, err := s.findGate(ctx, pipelineID, stage, name)
	if err != nil {
		return deploy.Gate{}, err
	}
	g.Status = deploy.GateStatusSkipped
	g.Evidence = evidence
	g.ResolvedAt = s.clock.Now()
	if err := s.ports.Gates.SaveGate(ctx, g); err != nil {
		return deploy.Gate{}, err
	}
	return g, nil
}

// List returns all gates for the given pipeline.
func (s *GateService) List(ctx context.Context, pipelineID string) ([]deploy.Gate, error) {
	return s.ports.Gates.ListByPipeline(ctx, pipelineID)
}

// Blocking returns all gates for the given pipeline that are currently
// preventing promotion (pending or failed status).
func (s *GateService) Blocking(ctx context.Context, pipelineID string) ([]deploy.Gate, error) {
	all, err := s.ports.Gates.ListByPipeline(ctx, pipelineID)
	if err != nil {
		return nil, err
	}
	out := make([]deploy.Gate, 0, len(all))
	for _, g := range all {
		if g.Blocks() {
			out = append(out, g)
		}
	}
	return out, nil
}

// findGate loads a gate by pipeline+stage+name using ListByStage and filtering
// by name. Returns deploy.ErrNotFound when no matching gate exists.
func (s *GateService) findGate(ctx context.Context, pipelineID string, stage deploy.Stage, name string) (deploy.Gate, error) {
	gates, err := s.ports.Gates.ListByStage(ctx, pipelineID, stage)
	if err != nil {
		return deploy.Gate{}, err
	}
	for _, g := range gates {
		if g.Name == name {
			return g, nil
		}
	}
	return deploy.Gate{}, deploy.ErrNotFound
}
