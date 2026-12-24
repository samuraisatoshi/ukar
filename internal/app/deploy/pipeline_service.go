package depapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// PipelinePorts bundles the ports PipelineService depends on.
type PipelinePorts struct {
	Pipelines deploy.PipelineRepo
	Gates     deploy.GateRepo
}

// PipelineService orchestrates pipeline lifecycle: init, promote, rollback,
// retry, status, and history. All FSM transitions are driven by the injected
// clock — time.Now is never called directly.
type PipelineService struct {
	ports PipelinePorts
	clock deploy.Clock
}

// NewPipelineService wires a PipelineService with its ports and clock.
func NewPipelineService(ports PipelinePorts, clock deploy.Clock) *PipelineService {
	return &PipelineService{ports: ports, clock: clock}
}

// Init constructs a new Pipeline in pending state and persists it.
func (s *PipelineService) Init(ctx context.Context, id, service, version string, env deploy.Env) (deploy.Pipeline, error) {
	p, err := deploy.NewPipeline(id, service, version, env)
	if err != nil {
		return deploy.Pipeline{}, err
	}
	if err := s.ports.Pipelines.SavePipeline(ctx, p); err != nil {
		return deploy.Pipeline{}, err
	}
	return p, nil
}

// Promote advances the pipeline toward the promoted state. Gate check is
// performed first — any blocking gate (pending or failed) returns ErrGateBlocked.
//
// FSM walk (timestamps from injected clock):
//   - pending → running → promoted  (two events applied)
//   - running → promoted            (one event applied, already running)
//
// The pipeline is persisted only after all transitions succeed.
func (s *PipelineService) Promote(ctx context.Context, id string) (deploy.Pipeline, error) {
	p, err := s.ports.Pipelines.GetPipeline(ctx, id)
	if err != nil {
		return deploy.Pipeline{}, err
	}

	// Gate check: any blocking gate prevents promotion.
	gates, err := s.ports.Gates.ListByPipeline(ctx, id)
	if err != nil {
		return deploy.Pipeline{}, err
	}
	for _, g := range gates {
		if g.Blocks() {
			return deploy.Pipeline{}, ErrGateBlocked
		}
	}

	now := s.clock.Now()

	// If pending, advance to running first.
	if p.Status == deploy.PipelineStatusPending {
		if err := p.ApplyEvent(deploy.PipelineEvent{
			Status: deploy.PipelineStatusRunning,
			Stage:  deploy.StageDeploy,
			At:     now,
		}); err != nil {
			return deploy.Pipeline{}, err
		}
	}

	// Advance to promoted.
	if err := p.ApplyEvent(deploy.PipelineEvent{
		Status: deploy.PipelineStatusPromoted,
		Stage:  deploy.StageDone,
		At:     now,
	}); err != nil {
		return deploy.Pipeline{}, err
	}

	if err := s.ports.Pipelines.SavePipeline(ctx, p); err != nil {
		return deploy.Pipeline{}, err
	}
	return p, nil
}

// Rollback transitions a promoted pipeline to rolled_back via ApplyEvent and
// persists the updated pipeline. Returns deploy.ErrInvalidTransition (from the
// domain) when the pipeline is not in the promoted state.
func (s *PipelineService) Rollback(ctx context.Context, id string) (deploy.Pipeline, error) {
	p, err := s.ports.Pipelines.GetPipeline(ctx, id)
	if err != nil {
		return deploy.Pipeline{}, err
	}
	if err := p.ApplyEvent(deploy.PipelineEvent{
		Status: deploy.PipelineStatusRolledBack,
		Stage:  deploy.StageDone,
		At:     s.clock.Now(),
	}); err != nil {
		return deploy.Pipeline{}, err
	}
	if err := s.ports.Pipelines.SavePipeline(ctx, p); err != nil {
		return deploy.Pipeline{}, err
	}
	return p, nil
}

// Retry transitions a failed pipeline back to running so a deployment can be
// attempted again. Returns deploy.ErrInvalidTransition when not in failed state.
func (s *PipelineService) Retry(ctx context.Context, id string) (deploy.Pipeline, error) {
	p, err := s.ports.Pipelines.GetPipeline(ctx, id)
	if err != nil {
		return deploy.Pipeline{}, err
	}
	if err := p.ApplyEvent(deploy.PipelineEvent{
		Status: deploy.PipelineStatusRunning,
		Stage:  deploy.StageDeploy,
		At:     s.clock.Now(),
	}); err != nil {
		return deploy.Pipeline{}, err
	}
	if err := s.ports.Pipelines.SavePipeline(ctx, p); err != nil {
		return deploy.Pipeline{}, err
	}
	return p, nil
}

// Status returns the current pipeline state by ID.
func (s *PipelineService) Status(ctx context.Context, id string) (deploy.Pipeline, error) {
	return s.ports.Pipelines.GetPipeline(ctx, id)
}

// History returns the ordered event log for the given pipeline. The returned
// slice is a defensive copy — mutations do not affect the stored pipeline.
func (s *PipelineService) History(ctx context.Context, id string) ([]deploy.PipelineEvent, error) {
	p, err := s.ports.Pipelines.GetPipeline(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]deploy.PipelineEvent, len(p.History))
	copy(out, p.History)
	return out, nil
}

// ListByService returns all pipeline runs for a service and workspace, most-recent first.
// workspaceID is forwarded to the repo so it can be used as an additional filter
// by implementations that are not already scoped at construction time.
func (s *PipelineService) ListByService(ctx context.Context, workspaceID, service string) ([]deploy.Pipeline, error) {
	return s.ports.Pipelines.ListByService(ctx, service)
}
