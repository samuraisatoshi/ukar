package pty

import (
	"errors"
	"time"
)

// AsyncJobStatus is the lifecycle state of a background bash job.
type AsyncJobStatus string

const (
	AsyncJobStatusPending   AsyncJobStatus = "pending"
	AsyncJobStatusRunning   AsyncJobStatus = "running"
	AsyncJobStatusDone      AsyncJobStatus = "done"
	AsyncJobStatusFailed    AsyncJobStatus = "failed"
	AsyncJobStatusCancelled AsyncJobStatus = "cancelled"
)

// IsTerminal reports whether the status is a final state.
func (s AsyncJobStatus) IsTerminal() bool {
	return s == AsyncJobStatusDone || s == AsyncJobStatusFailed || s == AsyncJobStatusCancelled
}

var (
	ErrAsyncJobNotFound = errors.New("pty: async bash job not found")
	ErrAsyncJobFinished = errors.New("pty: async bash job already finished")
)

// AsyncBashJob is the aggregate root for a background PTY execution.
type AsyncBashJob struct {
	JobID       string
	WorkspaceID string
	Command     string
	Env         string
	Workdir     string
	Status      AsyncJobStatus
	PID         int
	LogPath     string
	ExitCode    *int
	StartedAt   time.Time
	FinishedAt  *time.Time
	// ExpiresAt is set to StartedAt+24h — used by the TTL reaper.
	ExpiresAt time.Time
}

// AsyncBashJobRepo is the domain port for persisting async bash jobs.
type AsyncBashJobRepo interface {
	Save(job AsyncBashJob) error
	FindByID(jobID string) (AsyncBashJob, error)
	UpdateStatus(jobID string, status AsyncJobStatus, exitCode *int, finishedAt *time.Time) error
	UpdatePID(jobID string, pid int) error
	ListByWorkspace(workspaceID string, limit int) ([]AsyncBashJob, error)
	DeleteExpired() (int64, error)
}
