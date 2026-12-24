package workspacehealth

import (
	"github.com/samuraisatoshi/ukar/internal/domain/workspacehealth"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
	"context"
)

// HealthService implements wshttp.WorkspaceHealthSvc using domain ports.
type HealthService struct {
	graphReader   workspacehealth.DependencyGraphReader
	cbRepo        workspacehealth.CircuitBreakerRepo
	degradationRd workspacehealth.DegradationReader
}

// NewHealthService constructs a HealthService.
func NewHealthService(
	graphReader workspacehealth.DependencyGraphReader,
	cbRepo workspacehealth.CircuitBreakerRepo,
	degradationRd workspacehealth.DegradationReader,
) *HealthService {
	return &HealthService{
		graphReader:   graphReader,
		cbRepo:        cbRepo,
		degradationRd: degradationRd,
	}
}

// GetDeployHealth returns the workspace node status and full dep graph edges.
func (s *HealthService) GetDeployHealth(ctx context.Context, workspaceID string) (wshttp.DeployHealthResult, error) {
	node, err := s.graphReader.GetNode(ctx, workspaceID)
	if err != nil {
		return wshttp.DeployHealthResult{}, err
	}

	graph, err := s.graphReader.LoadGraph(ctx)
	if err != nil {
		return wshttp.DeployHealthResult{}, err
	}

	return wshttp.DeployHealthResult{
		WorkspaceID:   node.ID,
		OverallStatus: node.Status,
		DepGraph:      graph.Edges(),
	}, nil
}

// GetHealthSpecs returns circuit-breaker state plus last degradation event.
func (s *HealthService) GetHealthSpecs(ctx context.Context, workspaceID string) (wshttp.HealthSpecsResult, error) {
	// Validate workspace exists first.
	if _, err := s.graphReader.GetNode(ctx, workspaceID); err != nil {
		return wshttp.HealthSpecsResult{}, err
	}

	cb, err := s.cbRepo.Get(ctx, workspaceID)
	if err != nil {
		return wshttp.HealthSpecsResult{}, err
	}

	result := wshttp.HealthSpecsResult{
		WorkspaceID:  workspaceID,
		CircuitState: cb.State,
		Failures:     cb.Failures,
		Threshold:    cb.Threshold,
	}

	if cb.State == workspacehealth.CBOpen {
		result.DegradedPaths = []string{workspaceID}
	}

	events, err := s.degradationRd.ListRecent(ctx, workspaceID, 1)
	if err != nil {
		return wshttp.HealthSpecsResult{}, err
	}
	if len(events) > 0 {
		t := events[0].OccurredAt
		result.LastDegradationAt = &t
	}

	return result, nil
}

// GetDependencies returns workspaces this workspace depends on.
func (s *HealthService) GetDependencies(ctx context.Context, workspaceID string) ([]wshttp.WorkspaceRef, error) {
	if _, err := s.graphReader.GetNode(ctx, workspaceID); err != nil {
		return nil, err
	}

	graph, err := s.graphReader.LoadGraph(ctx)
	if err != nil {
		return nil, err
	}

	nodes := graph.Dependencies(workspaceID)
	return nodesToRefs(nodes), nil
}

// GetDependents returns workspaces that depend on this workspace.
func (s *HealthService) GetDependents(ctx context.Context, workspaceID string) ([]wshttp.WorkspaceRef, error) {
	if _, err := s.graphReader.GetNode(ctx, workspaceID); err != nil {
		return nil, err
	}

	graph, err := s.graphReader.LoadGraph(ctx)
	if err != nil {
		return nil, err
	}

	nodes := graph.Dependents(workspaceID)
	return nodesToRefs(nodes), nil
}

func nodesToRefs(nodes []workspacehealth.WorkspaceNode) []wshttp.WorkspaceRef {
	refs := make([]wshttp.WorkspaceRef, len(nodes))
	for i, n := range nodes {
		refs[i] = wshttp.WorkspaceRef{ID: n.ID, Name: n.Name, Status: n.Status}
	}
	return refs
}

// Ensure interface compliance at compile time.
var _ wshttp.WorkspaceHealthSvc = (*HealthService)(nil)
