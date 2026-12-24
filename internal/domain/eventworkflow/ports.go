package eventworkflow

import "context"

// EventWorkflowRepository persists and retrieves EventWorkflow aggregates.
type EventWorkflowRepository interface {
	// Save upserts an EventWorkflow by workspace+ID.
	Save(ctx context.Context, wf EventWorkflow) error
	// GetByWorkspace returns the EventWorkflow for the given workspace dir,
	// or ErrNotFound if none exists.
	GetByWorkspace(ctx context.Context, workspaceDir string) (EventWorkflow, error)
}

// DiffPort compares the current manifest state against a cached snapshot.
// Returns a human-readable diff summary. Implementations may be async or
// require external state — callers must handle ErrDiffNotImplemented.
type DiffPort interface {
	// Diff produces a diff report for the given workspace.
	Diff(ctx context.Context, workspaceDir string) (DiffResult, error)
}

// DiffResult holds the outcome of a manifest diff operation.
type DiffResult struct {
	// Status is "ok", "drift", or "not-implemented".
	Status string
	// Note provides human-readable context (always present when Status is "not-implemented").
	Note string
	// Added, Removed, Modified list keys of changed entities.
	Added    []string
	Removed  []string
	Modified []string
}

// PulumiGenerator emits infrastructure-as-code for an EventWorkflow.
// TODO: Go Pulumi SDK or TS sidecar — architectural decision pending
type PulumiGenerator interface {
	// GenerateSpec produces a Pulumi program specification for the workflow.
	GenerateSpec(ctx context.Context, wf EventWorkflow) (string, error)
}

// ValidationResult holds the structured output of manifest validation.
type ValidationResult struct {
	Valid        bool
	ErrorCount   int
	WarningCount int
	Findings     []ValidationFinding
}

// ValidationFinding is a single validation issue.
type ValidationFinding struct {
	Severity string // "error" | "warning" | "info"
	Check    string
	Message  string
}

// ErrNotFound is returned when a requested EventWorkflow record does not exist.
const ErrNotFound eventWorkflowError = "eventworkflow: record not found"

// ErrDiffNotImplemented is returned by DiffPort stubs.
const ErrDiffNotImplemented eventWorkflowError = "eventworkflow: diff not implemented"

type eventWorkflowError string

func (e eventWorkflowError) Error() string { return string(e) }
