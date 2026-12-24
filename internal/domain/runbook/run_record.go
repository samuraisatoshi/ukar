package runbook

import (
	"context"
	"time"
)

// RunStatus is the terminal outcome of a runbook execution.
type RunStatus string

const (
	RunSucceeded RunStatus = "succeeded"
	RunFailed    RunStatus = "failed"
	RunAborted   RunStatus = "aborted"
)

// StepResult is the audited outcome of a single executed step. The raw stdout/
// stderr is NOT stored here — only its absolute on-disk LogPath and an LLM
// Summary (which references that path). This keeps PG lean.
type StepResult struct {
	Index      int        `json:"index"`
	Target     StepTarget `json:"target"`
	Status     string     `json:"status"` // succeeded | failed | skipped
	ExitCode   int        `json:"exit_code"`
	DurationMs int64      `json:"duration_ms"`
	Detail     string     `json:"detail,omitempty"`
	LogPath    string     `json:"log_path,omitempty"` // absolute path to the full step log on disk
	Summary    string     `json:"summary,omitempty"`  // LLM summary (ends with the log path)
}

// RunRecord is the audit trail for one runbook execution.
type RunRecord struct {
	ID          string       `json:"id"`
	WorkspaceID string       `json:"workspace_id"`
	RunbookID   string       `json:"runbook_id"`
	Status      RunStatus    `json:"status"`
	Actor       string       `json:"actor,omitempty"`
	StartedAt   time.Time    `json:"started_at"`
	FinishedAt  time.Time    `json:"finished_at"`
	Steps       []StepResult `json:"steps"`
	Summary     string       `json:"summary,omitempty"` // overall run summary (LLM)
}

// RunAuditStore persists runbook execution audit records. Kept separate from
// RunbookStore (ISP) so runbook CRUD consumers are unaffected by audit needs.
type RunAuditStore interface {
	RecordRun(ctx context.Context, rec RunRecord) error
	// UpdateSummaries updates step summaries + the run summary for an existing
	// record (used by the async summarization goroutine).
	UpdateSummaries(ctx context.Context, rec RunRecord) error
	ListRuns(ctx context.Context, workspaceID, runbookID string, limit int) ([]RunRecord, error)
	// PruneRuns deletes runs of a runbook older than olderThan, ALWAYS keeping the
	// most recent one, and returns the absolute log directories of deleted runs so
	// the caller can remove them from disk.
	PruneRuns(ctx context.Context, workspaceID, runbookID string, olderThan time.Time) ([]string, error)
}
