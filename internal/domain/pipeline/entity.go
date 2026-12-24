package pipeline

import "time"

// Pipeline represents a CI/CD pipeline definition.
type Pipeline struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ProjectID  string `json:"project_id"`
	Definition string `json:"definition"`
	Version    string `json:"version"`
	Message    string `json:"message,omitempty"`
}

// RunStatus represents the status of a pipeline run.
type RunStatus string

const (
	RunStatusPending   RunStatus = "pending"
	RunStatusRunning   RunStatus = "running"
	RunStatusSucceeded RunStatus = "succeeded"
	RunStatusFailed    RunStatus = "failed"
	RunStatusCancelled RunStatus = "cancelled"
)

// PipelineRun is a single execution of a Pipeline.
type PipelineRun struct {
	RunID      string    `json:"run_id"`
	PipelineID string    `json:"pipeline_id"`
	Status     RunStatus `json:"status"`
	StartedAt  time.Time `json:"started_at,omitempty"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
	Branch     string    `json:"branch"`
	Message    string    `json:"message,omitempty"`
}

// Repository persists and retrieves Pipelines and PipelineRuns.
// Implementations must live in infra — this interface has zero infra imports.
type Repository interface {
	Activate(pipelineID, branch string) (PipelineRun, error)
	Cancel(runID string) (PipelineRun, error)
	Query(pipelineID string) (PipelineRun, error)
	Retry(runID string) (PipelineRun, error)
	Init(name, projectID string) (Pipeline, error)
	GetPipeline(pipelineID string) (Pipeline, error)
	BumpVersion(pipelineID, newVersion string) (Pipeline, error)
}
