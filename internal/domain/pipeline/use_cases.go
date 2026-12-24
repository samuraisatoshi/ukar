package pipeline

import "fmt"

// Service exposes pipeline use cases over a Repository.
type Service struct{ repo Repository }

// NewService constructs a Service backed by repo.
func NewService(repo Repository) *Service { return &Service{repo: repo} }

// Activate starts a new pipeline run for pipelineID on branch.
func (s *Service) Activate(pipelineID, branch string) (PipelineRun, error) {
	if pipelineID == "" {
		return PipelineRun{}, fmt.Errorf("pipeline_id is required")
	}
	return s.repo.Activate(pipelineID, branch)
}

// Cancel stops a running pipeline run identified by runID.
func (s *Service) Cancel(runID string) (PipelineRun, error) {
	if runID == "" {
		return PipelineRun{}, fmt.Errorf("run_id is required")
	}
	return s.repo.Cancel(runID)
}

// Query returns the latest run status for pipelineID.
func (s *Service) Query(pipelineID string) (PipelineRun, error) {
	if pipelineID == "" {
		return PipelineRun{}, fmt.Errorf("pipeline_id is required")
	}
	return s.repo.Query(pipelineID)
}

// Retry re-queues a failed pipeline run identified by runID.
func (s *Service) Retry(runID string) (PipelineRun, error) {
	if runID == "" {
		return PipelineRun{}, fmt.Errorf("run_id is required")
	}
	return s.repo.Retry(runID)
}

// Init creates a new pipeline definition with name in projectID.
func (s *Service) Init(name, projectID string) (Pipeline, error) {
	if name == "" {
		return Pipeline{}, fmt.Errorf("name is required")
	}
	if projectID == "" {
		return Pipeline{}, fmt.Errorf("project_id is required")
	}
	return s.repo.Init(name, projectID)
}

// BumpVersion updates the version field of pipelineID to newVersion.
func (s *Service) BumpVersion(pipelineID, newVersion string) (Pipeline, error) {
	if pipelineID == "" {
		return Pipeline{}, fmt.Errorf("pipeline_id is required")
	}
	if newVersion == "" {
		return Pipeline{}, fmt.Errorf("new_version is required")
	}
	return s.repo.BumpVersion(pipelineID, newVersion)
}
