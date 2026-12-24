package dmapp

import (
	"context"
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/google/uuid"
)

// AnalyzeAllTarget is one already-resolved-and-confined (root, mode) analyze
// target, built by the HTTP layer exactly as handleAnalyzeAll already does
// (ResolveAnalyzeAllTargets + confineRoot + workspace-dir fallback) — this
// package must not import internal/infra, so target resolution stays a
// caller concern, same convention as AnalyzeTarget in analyze_all.go.
type AnalyzeAllTarget struct {
	Name           string
	Root           string
	Language       string
	Mode           domainmap.ExtractMode
	IgnorePatterns []string
	// ResolveError, when non-empty, means the HTTP layer already determined
	// this target cannot be analyzed (e.g. confineRoot rejected its path).
	// runJob records it verbatim as that target's result without calling
	// Analyze — mirrors the synchronous handler's identical per-target
	// short-circuit for the same failure.
	ResolveError string
}

// AnalyzeAllTargetResult is the outcome of analyzing one AnalyzeAllTarget.
type AnalyzeAllTargetResult struct {
	Name          string
	Root          string
	Language      string
	Mode          domainmap.ExtractMode
	Status        string // "ok" | "error"
	Error         string
	EntityCount   int
	RelationCount int
}

// AnalyzeAllJobStatus mirrors AnalyzeJobStatus for a batch job.
type AnalyzeAllJobStatus string

const (
	AnalyzeAllJobRunning AnalyzeAllJobStatus = "running"
	AnalyzeAllJobDone    AnalyzeAllJobStatus = "done"
)

// AnalyzeAllJobView is an immutable-by-convention snapshot of a background
// analyze-all batch. Results accumulates one entry per target as each
// finishes, so a caller polling mid-run sees partial progress.
type AnalyzeAllJobView struct {
	JobID       string
	WorkspaceID string
	Status      AnalyzeAllJobStatus
	Results     []AnalyzeAllTargetResult
	StartedAt   time.Time
	FinishedAt  time.Time
}

// analyzeAllJob holds the mutable runtime state of a single background batch.
// All field mutations occur under mu.
type analyzeAllJob struct {
	mu   sync.Mutex
	view AnalyzeAllJobView
}

func (j *analyzeAllJob) snapshot() AnalyzeAllJobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	v := j.view
	v.Results = append([]AnalyzeAllTargetResult(nil), j.view.Results...)
	return v
}

// AnalyzeAllJobManager runs the same sequential per-target loop
// handleAnalyzeAll used to run synchronously, in a single background
// goroutine per workspace — the same one-goroutine-per-workspace shape as
// the already-shipped AnalyzeJobManager (CD-726), just with a loop body
// instead of a single Analyze call. Targets run one at a time in the order
// given, matching today's blocking behaviour's semantics exactly: a slow
// target no longer blocks the HTTP response, but it still does not run
// concurrently with the next one. One running batch per workspace at a time
// (idempotent Start), mirroring AnalyzeJobManager's contract.
type AnalyzeAllJobManager struct {
	svc   analyzeRunner
	clock domainmap.Clock

	// maxConcurrent caps concurrently-running batches across ALL workspaces.
	// 0 = unlimited. Deliberately a separate pool from AnalyzeJobManager's
	// (EP-118 W4) rather than a shared counter — coupling the two managers
	// would add cross-package state for a benefit this fix does not need.
	maxConcurrent int

	mu          sync.Mutex
	running     int
	byWorkspace map[string]*analyzeAllJob
	byJobID     map[string]*analyzeAllJob
}

// NewAnalyzeAllJobManager constructs an AnalyzeAllJobManager. Both arguments
// are required and must not be nil.
func NewAnalyzeAllJobManager(svc analyzeRunner, clock domainmap.Clock) *AnalyzeAllJobManager {
	return &AnalyzeAllJobManager{
		svc:         svc,
		clock:       clock,
		byWorkspace: make(map[string]*analyzeAllJob),
		byJobID:     make(map[string]*analyzeAllJob),
	}
}

// WithMaxConcurrent caps the number of analyze-all batches running
// concurrently across all workspaces. n <= 0 means unlimited. Returns the
// receiver for chaining.
func (m *AnalyzeAllJobManager) WithMaxConcurrent(n int) *AnalyzeAllJobManager {
	m.maxConcurrent = n
	return m
}

// Start enqueues a background batch analyzing every target in targets,
// sequentially, and returns the initial view plus created=true. It is
// idempotent: if a batch for workspaceID is already running, the existing
// batch's view is returned with created=false and no new batch is started —
// identical contract to AnalyzeJobManager.Start, so a caller resubmitting
// analyze-all-async before the previous run finished never duplicates work.
// At fleet capacity a new batch is refused with ErrJobCapacity (never an empty
// view); see 12-Scope-Docs/CD-DOMAINMAP-ASYNC-CAP-SKIP-SILENT.md.
func (m *AnalyzeAllJobManager) Start(ctx context.Context, workspaceID string, targets []AnalyzeAllTarget) (AnalyzeAllJobView, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, ok := m.byWorkspace[workspaceID]; ok {
		if snap := existing.snapshot(); snap.Status == AnalyzeAllJobRunning {
			return snap, false, nil
		}
	}

	if m.maxConcurrent > 0 && m.running >= m.maxConcurrent {
		return AnalyzeAllJobView{}, false, ErrJobCapacity
	}

	job := &analyzeAllJob{view: AnalyzeAllJobView{
		JobID:       uuid.NewString(),
		WorkspaceID: workspaceID,
		Status:      AnalyzeAllJobRunning,
		StartedAt:   m.clock.Now(),
	}}
	m.byWorkspace[workspaceID] = job
	m.byJobID[job.view.JobID] = job
	m.running++

	go m.runJob(job, targets)

	return job.snapshot(), true, nil
}

// runJob executes every target sequentially in a goroutine fully decoupled
// from the HTTP request context — a fresh background context, same
// analyzeJobTimeout ceiling AnalyzeJobManager already uses. A target that
// fails is recorded in Results as Status="error" and does NOT abort the
// remaining targets, preserving the exact failure-isolation semantics
// handleAnalyzeAll already documents ("a failure analyzing one target does
// not abort the others").
func (m *AnalyzeAllJobManager) runJob(job *analyzeAllJob, targets []AnalyzeAllTarget) {
	bgCtx, cancel := context.WithTimeout(context.Background(), analyzeJobTimeout)
	defer cancel()

	for _, tg := range targets {
		result := AnalyzeAllTargetResult{Name: tg.Name, Root: tg.Root, Language: tg.Language, Mode: tg.Mode}

		if tg.ResolveError != "" {
			result.Status = "error"
			result.Error = tg.ResolveError
			job.mu.Lock()
			job.view.Results = append(job.view.Results, result)
			job.mu.Unlock()
			continue
		}

		snap, err := m.svc.Analyze(bgCtx, domainmap.ExtractOptions{
			Root:           tg.Root,
			Mode:           tg.Mode,
			WorkspaceID:    job.view.WorkspaceID,
			Language:       tg.Language,
			IgnorePatterns: tg.IgnorePatterns,
		})
		if err != nil {
			result.Status = "error"
			result.Error = err.Error()
		} else {
			result.Status = "ok"
			result.EntityCount = snap.EntityCount
			result.RelationCount = snap.RelationCount
		}

		job.mu.Lock()
		job.view.Results = append(job.view.Results, result)
		job.mu.Unlock()
	}

	m.mu.Lock()
	m.running--
	m.mu.Unlock()

	job.mu.Lock()
	job.view.Status = AnalyzeAllJobDone
	job.view.FinishedAt = m.clock.Now()
	job.mu.Unlock()
}

// Status returns a snapshot of the requested batch job.
//
// Lookup order:
//   - If jobID is non-empty, the job is looked up by its JobID.
//   - Otherwise, the last (or running) batch for workspaceID is returned.
//
// Returns (zero, false) when no matching batch exists.
func (m *AnalyzeAllJobManager) Status(jobID, workspaceID string) (AnalyzeAllJobView, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if jobID != "" {
		j, ok := m.byJobID[jobID]
		if !ok {
			return AnalyzeAllJobView{}, false
		}
		return j.snapshot(), true
	}

	j, ok := m.byWorkspace[workspaceID]
	if !ok {
		return AnalyzeAllJobView{}, false
	}
	return j.snapshot(), true
}
