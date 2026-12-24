package dmapp

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/google/uuid"
)

// analyzeJobTimeout is the maximum wall-clock time a single background
// analyze run is allowed before its context is cancelled.
const analyzeJobTimeout = 30 * time.Minute

// ErrWorkspaceIDMismatch is returned by AnalyzeJobManager.Start when the
// workspaceID parameter and opts.WorkspaceID both carry a non-empty value
// and they disagree — a caller-side bug (the two were built from different
// sources) that must not silently persist a graph under whichever value
// happened to win. CD-DOMAINMAP-ANALYZE-CALLER-PARITY achado #5.
var ErrWorkspaceIDMismatch = errors.New("dmapp: workspaceID does not match opts.WorkspaceID")

// ErrJobCapacity: fleet cap full for a NEW job (not "already running"); see
// 12-Scope-Docs/CD-DOMAINMAP-ASYNC-CAP-SKIP-SILENT.md (Decisions).
var ErrJobCapacity = errors.New("dmapp: analysis capacity reached")

// AnalyzeJobStatus represents the lifecycle state of a background analyze job.
type AnalyzeJobStatus string

const (
	// AnalyzeJobRunning indicates the job goroutine is actively analyzing.
	AnalyzeJobRunning AnalyzeJobStatus = "running"
	// AnalyzeJobDone indicates the job completed successfully.
	AnalyzeJobDone AnalyzeJobStatus = "done"
	// AnalyzeJobFailed indicates the job terminated with an error.
	AnalyzeJobFailed AnalyzeJobStatus = "failed"
)

// AnalyzeJobView is an immutable snapshot of a background analyze job's state.
// All fields are safe to read without holding any lock (returned by value).
type AnalyzeJobView struct {
	// JobID is the unique identifier assigned at job creation.
	JobID string
	// WorkspaceID identifies the workspace being analyzed.
	WorkspaceID string
	// Status is the current lifecycle state of the job.
	Status AnalyzeJobStatus
	// EntityCount is the number of entities extracted (set on completion).
	EntityCount int
	// RelationCount is the number of relations extracted (set on completion).
	RelationCount int
	// StartedAt is the wall-clock time at which the job was created.
	StartedAt time.Time
	// FinishedAt is the wall-clock time at which the job completed or failed.
	// Zero value while the job is still running.
	FinishedAt time.Time
	// Error holds the error message when Status == AnalyzeJobFailed.
	Error string
}

// analyzeRunner is the narrow interface AnalyzeJobManager depends on.
// It is intentionally unexported to keep it scoped to this package.
// Satisfied by *AnalyzeService.
type analyzeRunner interface {
	Analyze(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.Snapshot, error)
}

// analyzeJob holds the mutable runtime state of a single background job.
// All field mutations must occur under AnalyzeJobManager.mu.
type analyzeJob struct {
	view AnalyzeJobView
	// done is closed when the goroutine finishes (success or failure).
	done chan struct{}
}

// snapshot returns a copy of the current view, safe to hand to callers.
func (j *analyzeJob) snapshot() AnalyzeJobView { return j.view }

// AnalyzeJobManager tracks background analyze jobs, enforcing one concurrent
// job per workspace. It is safe for concurrent use.
type AnalyzeJobManager struct {
	svc            analyzeRunner
	clock          domainmap.Clock
	timestampStore JobTimestampStore // optional; persists FinishedAt to PG

	// maxConcurrent caps concurrently-running analyze jobs across ALL workspaces
	// (EP-118 W4 fleet protection). 0 = unlimited.
	maxConcurrent int

	mu          sync.Mutex
	running     int                    // count of jobs currently in AnalyzeJobRunning
	byWorkspace map[string]*analyzeJob // last (or running) job per workspace
	byJobID     map[string]*analyzeJob // all jobs, keyed by JobID
}

// NewAnalyzeJobManager constructs an AnalyzeJobManager. All arguments are
// required and must not be nil.
func NewAnalyzeJobManager(svc analyzeRunner, clock domainmap.Clock) *AnalyzeJobManager {
	return &AnalyzeJobManager{
		svc:         svc,
		clock:       clock,
		byWorkspace: make(map[string]*analyzeJob),
		byJobID:     make(map[string]*analyzeJob),
	}
}

// WithTimestampStore attaches a persistent store so FinishedAt is upserted to
// PG on every job completion. Returns the receiver for chaining.
func (m *AnalyzeJobManager) WithTimestampStore(store JobTimestampStore) *AnalyzeJobManager {
	m.timestampStore = store
	return m
}

// WithMaxConcurrent caps the number of analyze jobs running concurrently across
// all workspaces (EP-118 W4). n <= 0 means unlimited. Returns the receiver.
func (m *AnalyzeJobManager) WithMaxConcurrent(n int) *AnalyzeJobManager {
	m.maxConcurrent = n
	return m
}

// Start initiates a background analyze for workspaceID and returns the initial
// view of the job plus created=true when a new job was started. It is
// idempotent: if a job for that workspace is already running, the existing
// job's view is returned with created=false and no new job is started.
// At fleet capacity a new job is refused with ErrJobCapacity (never an empty
// view); see 12-Scope-Docs/CD-DOMAINMAP-ASYNC-CAP-SKIP-SILENT.md.
//
// workspaceID is authoritative for job registration/lookup (m.byWorkspace,
// the returned AnalyzeJobView.WorkspaceID). If opts.WorkspaceID is set and
// disagrees with it, that is a caller bug — the two were built from
// different sources — and Start returns ErrWorkspaceIDMismatch rather than
// silently picking one (a workspace_id="" or wrong-workspace graph would
// otherwise persist unnoticed). If opts.WorkspaceID is empty, it is
// normalised to workspaceID before the job runs.
func (m *AnalyzeJobManager) Start(ctx context.Context, workspaceID string, opts domainmap.ExtractOptions) (AnalyzeJobView, bool, error) {
	if opts.WorkspaceID != "" && opts.WorkspaceID != workspaceID {
		return AnalyzeJobView{}, false, ErrWorkspaceIDMismatch
	}
	opts.WorkspaceID = workspaceID

	m.mu.Lock()
	defer m.mu.Unlock()

	// Idempotency guard: re-checked under the same lock used to register.
	if existing, ok := m.byWorkspace[workspaceID]; ok && existing.view.Status == AnalyzeJobRunning {
		return existing.snapshot(), false, nil
	}

	// Fleet cap (EP-118 W4): refuse a new job at capacity (CD-DOMAINMAP-ASYNC-CAP-SKIP-SILENT).
	if m.maxConcurrent > 0 && m.running >= m.maxConcurrent {
		return AnalyzeJobView{}, false, ErrJobCapacity
	}

	job := &analyzeJob{
		view: AnalyzeJobView{
			JobID:       uuid.NewString(),
			WorkspaceID: workspaceID,
			Status:      AnalyzeJobRunning,
			StartedAt:   m.clock.Now(),
		},
		done: make(chan struct{}),
	}

	m.byWorkspace[workspaceID] = job
	m.byJobID[job.view.JobID] = job
	m.running++

	go m.runJob(job, opts)

	return job.snapshot(), true, nil
}

// runJob executes the analysis in a goroutine that is fully decoupled from the
// HTTP request context. It uses a fresh context with analyzeJobTimeout.
func (m *AnalyzeJobManager) runJob(job *analyzeJob, opts domainmap.ExtractOptions) {
	defer close(job.done)

	bgCtx, cancel := context.WithTimeout(context.Background(), analyzeJobTimeout)
	defer cancel()

	snap, err := m.svc.Analyze(bgCtx, opts)
	succeeded := err == nil

	m.mu.Lock()
	m.running--
	job.view.FinishedAt = m.clock.Now()
	if err != nil {
		job.view.Status = AnalyzeJobFailed
		job.view.Error = err.Error()
	} else {
		job.view.Status = AnalyzeJobDone
		job.view.EntityCount = snap.EntityCount
		job.view.RelationCount = snap.RelationCount
	}
	finishedAt := job.view.FinishedAt
	workspaceID := job.view.WorkspaceID
	m.mu.Unlock()

	if m.timestampStore != nil && succeeded {
		_ = m.timestampStore.UpsertFinishedAt(bgCtx, workspaceID, JobTypeAnalyze, finishedAt)
	}
}

// Status returns a snapshot of the requested job.
//
// Lookup order:
//   - If jobID is non-empty, the job is looked up by its JobID.
//   - Otherwise, the last (or running) job for workspaceID is returned.
//
// Returns (zero, false) when no matching job exists.
func (m *AnalyzeJobManager) Status(jobID, workspaceID string) (AnalyzeJobView, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if jobID != "" {
		j, ok := m.byJobID[jobID]
		if !ok {
			return AnalyzeJobView{}, false
		}
		return j.snapshot(), true
	}

	j, ok := m.byWorkspace[workspaceID]
	if !ok {
		return AnalyzeJobView{}, false
	}
	return j.snapshot(), true
}
