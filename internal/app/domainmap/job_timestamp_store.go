package dmapp

import (
	"context"
	"time"
)

// JobTimestampStore persists the last finished_at per workspace+job-type so
// the ReviewFreshnessGate survives ukar-core restarts. Implemented by the PG
// adapter; used by job managers (write) and ReviewFreshnessAdapter (read).
type JobTimestampStore interface {
	UpsertFinishedAt(ctx context.Context, workspaceID, jobType string, finishedAt time.Time) error
	GetFinishedAt(ctx context.Context, workspaceID, jobType string) (time.Time, bool, error)
}

// Job type constants shared between managers and the freshness adapter.
const (
	JobTypeAnalyze  = "analyze"
	JobTypeRAGIndex = "rag-index"
)
