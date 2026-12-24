package deploy

import (
	"context"
	"time"
)

// Clock is the port through which the application layer supplies wall-clock
// time. The domain never reads the system clock directly; adapters inject a
// real clock at the composition root (and a fixed clock in tests).
type Clock interface {
	// Now returns the current time.
	Now() time.Time
}

// ManifestRepo persists and retrieves deployment manifests.
// ISP: ≤5 methods.
type ManifestRepo interface {
	// GetManifest returns the manifest for the given service+env pair, or
	// ErrNotFound when absent.
	GetManifest(ctx context.Context, service string, env Env) (Manifest, error)
	// SaveManifest upserts a manifest keyed by (Service, Env) — idempotent.
	SaveManifest(ctx context.Context, m Manifest) error
	// ListManifests returns all manifests for the given environment. An empty
	// env returns all environments.
	ListManifests(ctx context.Context, env Env) ([]Manifest, error)
	// DeleteManifest removes the manifest for service+env. Deleting a missing
	// manifest is a no-op (not an error). Used by EP-117 promotion to move a
	// manifest between governance scopes.
	DeleteManifest(ctx context.Context, service string, env Env) error
}

// PipelineRepo persists and retrieves deployment pipeline runs.
// ISP: ≤5 methods.
type PipelineRepo interface {
	// GetPipeline returns the pipeline by ID or ErrNotFound.
	GetPipeline(ctx context.Context, id string) (Pipeline, error)
	// SavePipeline upserts the pipeline by ID — idempotent.
	SavePipeline(ctx context.Context, p Pipeline) error
	// ListByService returns all pipeline runs for the given service, ordered by
	// creation time descending (most recent first).
	ListByService(ctx context.Context, service string) ([]Pipeline, error)
}

// GateRepo persists and queries deployment gates.
// ISP: ≤5 methods.
type GateRepo interface {
	// SaveGate upserts a gate keyed by (Pipeline, Stage, Name) — idempotent.
	SaveGate(ctx context.Context, g Gate) error
	// ListByPipeline returns all gates for the given pipeline ID.
	ListByPipeline(ctx context.Context, pipelineID string) ([]Gate, error)
	// ListByStage returns all gates for the given pipeline ID and stage.
	ListByStage(ctx context.Context, pipelineID string, stage Stage) ([]Gate, error)
}

// LogPort parses and assesses raw deployment log payloads. Inputs are raw
// bytes or line slices; outputs are structured findings. The domain declares
// the interface; parsing logic lives in the infrastructure layer.
// ISP: ≤5 methods.
type LogPort interface {
	// Parse extracts structured log entries from raw bytes.
	Parse(ctx context.Context, raw []byte) ([]LogEntry, error)
	// Assess evaluates a set of log lines and returns a list of findings
	// (warnings, errors, anomalies) relevant to the deployment.
	Assess(ctx context.Context, lines []string) ([]LogFinding, error)
}

// LogEntry is a single structured log line emitted by the deploy infrastructure.
type LogEntry struct {
	// Level is the severity (e.g. "INFO", "WARN", "ERROR").
	Level string
	// Message is the log message text.
	Message string
	// Labels are arbitrary key-value metadata attached to the entry.
	Labels map[string]string
}

// LogFinding is an anomaly or issue surfaced by LogPort.Assess.
type LogFinding struct {
	// Severity is the assessed severity (e.g. "warning", "critical").
	Severity string
	// Summary is the human-readable description of the finding.
	Summary string
	// Line is the 1-based source line number (0 if not applicable).
	Line int
}

// Reconciler applies a Manifest against live infrastructure. The cloud adapter
// arrives in W6; the interface is declared here so the application layer can
// depend on the abstraction and fail-fast when no adapter is wired.
// ISP: single method.
type Reconciler interface {
	// Reconcile applies m to the live environment and returns a summary of what
	// changed. Returns ErrReconcilerUnavailable when the adapter is not wired.
	Reconcile(ctx context.Context, m Manifest) (ReconcileResult, error)
}

// ValidationError describes a single structural problem found in an entity
// graph. Code is a stable machine-readable token (e.g. "unresolved-ref",
// "missing-attr", "cycle"); Message is the human-readable explanation.
type ValidationError struct {
	// EntityID is the entity the problem relates to ("" for graph-wide issues).
	EntityID string
	// Code is the stable machine-readable classification.
	Code string
	// Message is the human-readable description.
	Message string
}

// EntityGraphRepo loads and validates deploy entity graphs from a workspace.
// The domain declares the interface; YAML parsing and filesystem access live in
// the application/infrastructure layers (see CD-105 GraphBuilder).
// ISP: ≤5 methods.
type EntityGraphRepo interface {
	// Load builds the entity graph for the given workspace directory.
	Load(workspaceDir string) (DeployEntityGraph, error)
	// Validate returns the structural problems found in g (empty when valid).
	Validate(g DeployEntityGraph) []ValidationError
}
