// Package pipeline provides a stub implementation of domain/pipeline.Repository.
// A full ADO-backed implementation would call the Azure DevOps REST API using
// AZURE_DEVOPS_PAT from env — PAT is never logged or returned in plain text.
package pipeline

import (
	"fmt"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/pipeline"
)

// StubRepository implements pipeline.Repository with in-memory stub data.
// Replace with an ADO-backed implementation once ADO credentials are wired.
type StubRepository struct{}

// NewStubRepository constructs a StubRepository.
func NewStubRepository() *StubRepository { return &StubRepository{} }

// compile-time assertion
var _ pipeline.Repository = (*StubRepository)(nil)

func (r *StubRepository) Activate(pipelineID, branch string) (pipeline.PipelineRun, error) {
	return pipeline.PipelineRun{
		RunID:      fmt.Sprintf("run-%s-%d", pipelineID, time.Now().UnixMilli()),
		PipelineID: pipelineID,
		Status:     pipeline.RunStatusRunning,
		StartedAt:  time.Now().UTC(),
		Branch:     branch,
		Message:    "pipeline activated",
	}, nil
}

func (r *StubRepository) Cancel(runID string) (pipeline.PipelineRun, error) {
	return pipeline.PipelineRun{
		RunID:      runID,
		Status:     pipeline.RunStatusCancelled,
		FinishedAt: time.Now().UTC(),
		Message:    "pipeline cancelled",
	}, nil
}

func (r *StubRepository) Query(pipelineID string) (pipeline.PipelineRun, error) {
	return pipeline.PipelineRun{
		RunID:      fmt.Sprintf("run-%s-latest", pipelineID),
		PipelineID: pipelineID,
		Status:     pipeline.RunStatusSucceeded,
		StartedAt:  time.Now().UTC().Add(-5 * time.Minute),
		FinishedAt: time.Now().UTC(),
		Message:    "latest run",
	}, nil
}

func (r *StubRepository) Retry(runID string) (pipeline.PipelineRun, error) {
	return pipeline.PipelineRun{
		RunID:     fmt.Sprintf("%s-retry", runID),
		Status:    pipeline.RunStatusRunning,
		StartedAt: time.Now().UTC(),
		Message:   "pipeline retried",
	}, nil
}

func (r *StubRepository) Init(name, projectID string) (pipeline.Pipeline, error) {
	return pipeline.Pipeline{
		ID:        fmt.Sprintf("pipe-%s-%d", name, time.Now().UnixMilli()),
		Name:      name,
		ProjectID: projectID,
		Version:   "1.0.0",
	}, nil
}

func (r *StubRepository) GetPipeline(pipelineID string) (pipeline.Pipeline, error) {
	return pipeline.Pipeline{
		ID:      pipelineID,
		Name:    pipelineID,
		Version: "1.0.0",
	}, nil
}

func (r *StubRepository) BumpVersion(pipelineID, newVersion string) (pipeline.Pipeline, error) {
	return pipeline.Pipeline{
		ID:      pipelineID,
		Name:    pipelineID,
		Version: newVersion,
		Message: fmt.Sprintf("version bumped to %s", newVersion),
	}, nil
}
