package dmapp

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/google/uuid"
)

// backgroundJobTimeout is the floor wall-clock time a single background
// reindex run is allowed before its context is cancelled. jobTimeoutFor scales
// this up for large workspaces (CD-RAG-INDEX-BATCH-TIMEOUT-FIX) — a fixed 30min
// ceiling was too tight for 20k+ entity workspaces even after batching.
const backgroundJobTimeout = 30 * time.Minute

// perEntityTimeoutBudget is the wall-clock allowance added per entity on top
// of backgroundJobTimeout, sized generously above observed batched-embed
// throughput so normal runs finish well inside the budget.
const perEntityTimeoutBudget = 150 * time.Millisecond

// jobTimeoutFor returns the background job timeout for a workspace with total
// entities: backgroundJobTimeout, or total*perEntityTimeoutBudget if larger.
func jobTimeoutFor(total int) time.Duration {
	scaled := time.Duration(total) * perEntityTimeoutBudget
	if scaled > backgroundJobTimeout {
		return scaled
	}
	return backgroundJobTimeout
}

// RAGIndexJobStatus represents the lifecycle state of a background reindex job.
type RAGIndexJobStatus string

const (
	// RAGIndexJobRunning indicates the job goroutine is actively indexing.
	RAGIndexJobRunning RAGIndexJobStatus = "running"
	// RAGIndexJobDone indicates the job completed successfully.
	RAGIndexJobDone RAGIndexJobStatus = "done"
	// RAGIndexJobFailed indicates the job terminated with an error.
	RAGIndexJobFailed RAGIndexJobStatus = "failed"
)

// RAGIndexJobView is an immutable snapshot of a background reindex job's state.
// All fields are safe to read without holding any lock (returned by value).
type RAGIndexJobView struct {
	// JobID is the unique identifier assigned at job creation.
	JobID string
	// WorkspaceID identifies the workspace being indexed.
	WorkspaceID string
	// Status is the current lifecycle state of the job.
	Status RAGIndexJobStatus
	// IndexedCount is the number of entities indexed so far (updated live).
	IndexedCount int
	// Total is the number of entities to be indexed (set after list).
	Total int
	// StartedAt is the wall-clock time at which the job was created.
	StartedAt time.Time
	// FinishedAt is the wall-clock time at which the job completed or failed.
	// Zero value while the job is still running.
	FinishedAt time.Time
	// Error holds the error message when Status == RAGIndexJobFailed.
	Error string
	// SkippedOrphan is the number of entities left out because only a removable orphan layer
	// owns their file; DeletedStale the number of stale corpus chunks the run removed; MoreStale
	// is true when that cleanup stopped at its cap. Set when the run ends.
	SkippedOrphan int
	DeletedStale  int
	MoreStale     bool
}

// ragIndexRunner is the narrow interface RAGIndexJobManager depends on.
// It is intentionally unexported to keep it scoped to this package.
type ragIndexRunner interface {
	// Cooldown checks the rate-limit window without performing indexing.
	// force=true always returns nil, bypassing the cooldown.
	Cooldown(workspaceID string, force bool) error
	// IndexAllWithProgress indexes the entities of the workspace, calling onProgress as
	// batches complete, then cleans the stale chunks. force=true bypasses the cooldown.
	IndexAllWithProgress(ctx context.Context, workspaceID string, force bool, onProgress func(indexed, total int)) (RAGIndexReport, error)
}

// ragIndexJob holds the mutable runtime state of a single background job.
// All field mutations must occur under RAGIndexJobManager.mu.
type ragIndexJob struct {
	view RAGIndexJobView
	// done is closed when the goroutine finishes (success or failure).
	done chan struct{}
}

// snapshot returns a copy of the current view, safe to hand to callers.
func (j *ragIndexJob) snapshot() RAGIndexJobView { return j.view }

// RAGIndexJobManager tracks background RAG reindex jobs, enforcing one
// concurrent job per workspace. It is safe for concurrent use.
type RAGIndexJobManager struct {
	svc            ragIndexRunner
	reader         domainmap.EntityReader
	clock          domainmap.Clock
	timestampStore JobTimestampStore // optional; persists FinishedAt to PG

	mu          sync.Mutex
	byWorkspace map[string]*ragIndexJob // last (or running) job per workspace
	byJobID     map[string]*ragIndexJob // all jobs, keyed by JobID
}

// NewRAGIndexJobManager constructs a RAGIndexJobManager. All arguments are
// required and must not be nil.
func NewRAGIndexJobManager(svc ragIndexRunner, reader domainmap.EntityReader, clock domainmap.Clock) *RAGIndexJobManager {
	return &RAGIndexJobManager{
		svc:         svc,
		reader:      reader,
		clock:       clock,
		byWorkspace: make(map[string]*ragIndexJob),
		byJobID:     make(map[string]*ragIndexJob),
	}
}

// WithTimestampStore attaches a persistent store so FinishedAt is upserted to
// PG on every job completion. Returns the receiver for chaining.
func (m *RAGIndexJobManager) WithTimestampStore(store JobTimestampStore) *RAGIndexJobManager {
	m.timestampStore = store
	return m
}

// Start initiates a background reindex for workspaceID and returns the initial
// view of the job plus created=true when a new job was started. It is
// idempotent: if a job for that workspace is already running, the existing
// job's view is returned with created=false and no new job is started — even
// when force is true, since force only bypasses the cooldown, never the
// concurrent-job guard.
//
// Errors:
//   - domainmap.ErrReindexRateLimited when the cooldown has not elapsed and
//     force is false.
//   - A wrapped error when reader.List fails during total-count pre-fetch.
func (m *RAGIndexJobManager) Start(ctx context.Context, workspaceID string, force bool) (RAGIndexJobView, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Idempotency guard: re-checked under the same lock used to register.
	// Applies regardless of force — force bypasses the cooldown, not this.
	if existing, ok := m.byWorkspace[workspaceID]; ok && existing.view.Status == RAGIndexJobRunning {
		return existing.snapshot(), false, nil
	}

	// Cooldown check (synchronous, no indexing performed).
	if err := m.svc.Cooldown(workspaceID, force); err != nil {
		return RAGIndexJobView{}, false, err
	}

	// Pre-fetch entity count so callers see a meaningful Total immediately.
	entities, err := m.reader.List(ctx, workspaceID)
	if err != nil {
		return RAGIndexJobView{}, false, fmt.Errorf("domainmap rag-index job: list entities: %w", err)
	}

	job := &ragIndexJob{
		view: RAGIndexJobView{
			JobID:       uuid.NewString(),
			WorkspaceID: workspaceID,
			Status:      RAGIndexJobRunning,
			Total:       len(entities),
			StartedAt:   m.clock.Now(),
		},
		done: make(chan struct{}),
	}

	m.byWorkspace[workspaceID] = job
	m.byJobID[job.view.JobID] = job

	go m.runJob(job, workspaceID, force)

	return job.snapshot(), true, nil
}

// runJob executes the indexing in a goroutine that is fully decoupled from the
// HTTP request context. It uses a fresh context with backgroundJobTimeout.
func (m *RAGIndexJobManager) runJob(job *ragIndexJob, workspaceID string, force bool) {
	defer close(job.done)

	bgCtx, cancel := context.WithTimeout(context.Background(), jobTimeoutFor(job.view.Total))
	defer cancel()

	// Progress callback: update indexed/total under mutex.
	onProgress := func(indexed, total int) {
		m.mu.Lock()
		job.view.IndexedCount = indexed
		job.view.Total = total
		m.mu.Unlock()
	}

	report, err := m.svc.IndexAllWithProgress(bgCtx, workspaceID, force, onProgress)
	succeeded := err == nil

	m.mu.Lock()
	job.view.FinishedAt = m.clock.Now()
	job.view.SkippedOrphan, job.view.DeletedStale, job.view.MoreStale = report.SkippedOrphan, report.DeletedStale, report.MoreStale
	if err != nil {
		job.view.Status = RAGIndexJobFailed
		job.view.Error = err.Error()
	} else {
		job.view.Status = RAGIndexJobDone
		job.view.IndexedCount = report.Indexed
	}
	finishedAt := job.view.FinishedAt
	m.mu.Unlock()

	if m.timestampStore != nil && succeeded {
		_ = m.timestampStore.UpsertFinishedAt(bgCtx, workspaceID, JobTypeRAGIndex, finishedAt)
	}
}

// Status returns a snapshot of the requested job.
//
// Lookup order:
//   - If jobID is non-empty, the job is looked up by its JobID.
//   - Otherwise, the last (or running) job for workspaceID is returned.
//
// Returns (zero, false) when no matching job exists.
func (m *RAGIndexJobManager) Status(jobID, workspaceID string) (RAGIndexJobView, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if jobID != "" {
		j, ok := m.byJobID[jobID]
		if !ok {
			return RAGIndexJobView{}, false
		}
		return j.snapshot(), true
	}

	j, ok := m.byWorkspace[workspaceID]
	if !ok {
		return RAGIndexJobView{}, false
	}
	return j.snapshot(), true
}
