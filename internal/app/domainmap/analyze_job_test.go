package dmapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ── stubs for AnalyzeJobManager ──────────────────────────────────────────────

// stubAnalyzeRunner implements analyzeRunner for job tests.
type stubAnalyzeRunner struct {
	// analyzeErr is returned by Analyze when non-nil.
	analyzeErr error
	// entityCount/relationCount are the counts returned on success.
	entityCount   int
	relationCount int
	// block, when non-nil, is received before analyze proceeds (for concurrency
	// tests). Send a struct{}{} to unblock.
	block chan struct{}
}

func (s *stubAnalyzeRunner) Analyze(_ context.Context, _ domainmap.ExtractOptions) (domainmap.Snapshot, error) {
	if s.block != nil {
		<-s.block
	}
	if s.analyzeErr != nil {
		return domainmap.Snapshot{}, s.analyzeErr
	}
	return domainmap.Snapshot{
		EntityCount:   s.entityCount,
		RelationCount: s.relationCount,
	}, nil
}

// waitDoneAnalyze blocks until the job's done channel is closed or the timeout elapses.
func waitDoneAnalyze(t *testing.T, job *analyzeJob, timeout time.Duration) {
	t.Helper()
	select {
	case <-job.done:
	case <-time.After(timeout):
		t.Fatal("timed out waiting for analyze job to finish")
	}
}

// analyzeJobByID returns the internal analyzeJob for the given jobID (test helper).
func analyzeJobByID(m *AnalyzeJobManager, id string) *analyzeJob {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.byJobID[id]
}

// ── tests ─────────────────────────────────────────────────────────────────────

// TestAnalyzeJobManager_GlobalCap verifies the EP-118 W4 fleet cap: with
// maxConcurrent=1, a second workspace's analyze is refused with ErrJobCapacity
// (and an empty view) while the first runs, and can start once it finishes.
func TestAnalyzeJobManager_GlobalCap(t *testing.T) {
	block := make(chan struct{})
	m := NewAnalyzeJobManager(&stubAnalyzeRunner{block: block}, realClock{}).WithMaxConcurrent(1)

	viewA, createdA, errA := m.Start(context.Background(), "WS-A", domainmap.ExtractOptions{WorkspaceID: "WS-A"})
	if errA != nil || !createdA {
		t.Fatalf("job A must start; created=%v err=%v", createdA, errA)
	}
	viewB, createdB, errB := m.Start(context.Background(), "WS-B", domainmap.ExtractOptions{WorkspaceID: "WS-B"})
	if !errors.Is(errB, ErrJobCapacity) || createdB || viewB.JobID != "" {
		t.Fatalf("job B must be refused with ErrJobCapacity and an empty view; got view=%+v created=%v err=%v", viewB, createdB, errB)
	}
	if _, ok := m.Status("", "WS-B"); ok {
		t.Fatal("a refused job must not be registered")
	}

	close(block)
	waitDoneAnalyze(t, analyzeJobByID(m, viewA.JobID), 2*time.Second)

	if _, createdB2, err := m.Start(context.Background(), "WS-B", domainmap.ExtractOptions{WorkspaceID: "WS-B"}); err != nil || !createdB2 {
		t.Fatalf("job B must start after A finished (cap freed); created=%v err=%v", createdB2, err)
	}
}

// TestAnalyzeJobManager_RunningWinsOverCapacity verifies precedence: a workspace
// that already has a running job gets it back even when the cap is full.
func TestAnalyzeJobManager_RunningWinsOverCapacity(t *testing.T) {
	block := make(chan struct{})
	m := NewAnalyzeJobManager(&stubAnalyzeRunner{block: block}, realClock{}).WithMaxConcurrent(1)
	opts := domainmap.ExtractOptions{WorkspaceID: "WS-P"}

	first, created, err := m.Start(context.Background(), "WS-P", opts)
	if err != nil || !created {
		t.Fatalf("first Start: created=%v err=%v", created, err)
	}
	again, created, err := m.Start(context.Background(), "WS-P", opts)
	if err != nil || created || again.JobID != first.JobID {
		t.Fatalf("same workspace at capacity must get its running job back; got view=%+v created=%v err=%v", again, created, err)
	}

	close(block)
	waitDoneAnalyze(t, analyzeJobByID(m, first.JobID), 2*time.Second)
}

// TestAnalyzeJobManager_HappyPath verifies that a successful analyze run
// results in status=done with EntityCount and RelationCount populated.
func TestAnalyzeJobManager_HappyPath(t *testing.T) {
	runner := &stubAnalyzeRunner{entityCount: 7, relationCount: 3}
	mgr := NewAnalyzeJobManager(runner, fixedClock{t: time.Now()})

	view, created, err := mgr.Start(context.Background(), "ws-happy", domainmap.ExtractOptions{WorkspaceID: "ws-happy"})
	if err != nil {
		t.Fatalf("Start: unexpected error: %v", err)
	}
	if !created {
		t.Fatal("expected created=true for a fresh job")
	}
	if view.Status != AnalyzeJobRunning {
		t.Fatalf("expected running, got %s", view.Status)
	}

	// Wait for the goroutine to finish.
	job := analyzeJobByID(mgr, view.JobID)
	waitDoneAnalyze(t, job, 5*time.Second)

	final, ok := mgr.Status(view.JobID, "")
	if !ok {
		t.Fatal("Status: job not found")
	}
	if final.Status != AnalyzeJobDone {
		t.Fatalf("expected done, got %s (err=%q)", final.Status, final.Error)
	}
	if final.EntityCount != 7 {
		t.Fatalf("EntityCount: want 7, got %d", final.EntityCount)
	}
	if final.RelationCount != 3 {
		t.Fatalf("RelationCount: want 3, got %d", final.RelationCount)
	}
	if final.FinishedAt.IsZero() {
		t.Fatal("FinishedAt must be non-zero after completion")
	}
}

// TestAnalyzeJobManager_Failure verifies that an analyzer error propagates to
// status=failed with the Error field populated.
func TestAnalyzeJobManager_Failure(t *testing.T) {
	analyzeErr := errors.New("extractor: timeout")
	runner := &stubAnalyzeRunner{analyzeErr: analyzeErr}
	mgr := NewAnalyzeJobManager(runner, fixedClock{t: time.Now()})

	view, _, err := mgr.Start(context.Background(), "ws-fail", domainmap.ExtractOptions{WorkspaceID: "ws-fail"})
	if err != nil {
		t.Fatalf("Start: unexpected error: %v", err)
	}

	job := analyzeJobByID(mgr, view.JobID)
	waitDoneAnalyze(t, job, 5*time.Second)

	final, _ := mgr.Status(view.JobID, "")
	if final.Status != AnalyzeJobFailed {
		t.Fatalf("expected failed, got %s", final.Status)
	}
	if final.Error == "" {
		t.Fatal("Error field must be populated on failure")
	}
	if final.FinishedAt.IsZero() {
		t.Fatal("FinishedAt must be set on failure")
	}
}

// TestAnalyzeJobManager_ConcurrentStartIdempotent verifies that a second Start
// call while a job is running returns the same JobID (no duplicate job).
func TestAnalyzeJobManager_ConcurrentStartIdempotent(t *testing.T) {
	block := make(chan struct{})
	runner := &stubAnalyzeRunner{entityCount: 2, relationCount: 1, block: block}
	mgr := NewAnalyzeJobManager(runner, fixedClock{t: time.Now()})

	first, created, err := mgr.Start(context.Background(), "ws-idem", domainmap.ExtractOptions{WorkspaceID: "ws-idem"})
	if err != nil {
		t.Fatalf("first Start: %v", err)
	}
	if !created {
		t.Fatal("first Start: expected created=true")
	}

	// Second Start while the job is blocked (still running).
	second, created, err := mgr.Start(context.Background(), "ws-idem", domainmap.ExtractOptions{WorkspaceID: "ws-idem"})
	if err != nil {
		t.Fatalf("second Start: %v", err)
	}
	if created {
		t.Fatal("second Start: expected created=false while job is running")
	}
	if first.JobID != second.JobID {
		t.Fatalf("expected same JobID, got %q vs %q", first.JobID, second.JobID)
	}

	// Unblock the runner and wait for the job to finish.
	close(block)
	job := analyzeJobByID(mgr, first.JobID)
	waitDoneAnalyze(t, job, 5*time.Second)

	final, _ := mgr.Status(first.JobID, "")
	if final.Status != AnalyzeJobDone {
		t.Fatalf("expected done after unblock, got %s", final.Status)
	}
}

// TestAnalyzeJobManager_StatusByWorkspace verifies lookup by workspaceID when
// jobID is empty.
func TestAnalyzeJobManager_StatusByWorkspace(t *testing.T) {
	runner := &stubAnalyzeRunner{entityCount: 1}
	mgr := NewAnalyzeJobManager(runner, fixedClock{t: time.Now()})

	view, _, _ := mgr.Start(context.Background(), "ws-byws", domainmap.ExtractOptions{WorkspaceID: "ws-byws"})

	job := analyzeJobByID(mgr, view.JobID)
	waitDoneAnalyze(t, job, 5*time.Second)

	// Lookup by workspace, not by jobID.
	got, ok := mgr.Status("", "ws-byws")
	if !ok {
		t.Fatal("Status by workspaceID: job not found")
	}
	if got.JobID != view.JobID {
		t.Fatalf("JobID mismatch: want %q, got %q", view.JobID, got.JobID)
	}
}

// TestAnalyzeJobManager_MissingJob verifies that (zero, false) is returned
// when no job exists for a workspace or jobID.
func TestAnalyzeJobManager_MissingJob(t *testing.T) {
	mgr := NewAnalyzeJobManager(&stubAnalyzeRunner{}, fixedClock{t: time.Now()})

	if _, ok := mgr.Status("no-such-id", ""); ok {
		t.Fatal("expected false for unknown jobID")
	}
	if _, ok := mgr.Status("", "no-such-ws"); ok {
		t.Fatal("expected false for unknown workspaceID")
	}
}

// TestAnalyzeJobManager_Start_WorkspaceIDMismatchRejected is the regression
// test for achado #5 (CD-DOMAINMAP-ANALYZE-CALLER-PARITY): a caller passing
// two disagreeing non-empty workspace IDs must get ErrWorkspaceIDMismatch,
// never silently persist a job under one of them.
func TestAnalyzeJobManager_Start_WorkspaceIDMismatchRejected(t *testing.T) {
	mgr := NewAnalyzeJobManager(&stubAnalyzeRunner{}, fixedClock{t: time.Now()})

	_, created, err := mgr.Start(context.Background(), "ws-a", domainmap.ExtractOptions{WorkspaceID: "ws-b"})
	if !errors.Is(err, ErrWorkspaceIDMismatch) {
		t.Fatalf("expected ErrWorkspaceIDMismatch, got %v", err)
	}
	if created {
		t.Error("mismatch must not create a job")
	}
	if _, ok := mgr.Status("", "ws-a"); ok {
		t.Error("mismatch must not register a job under either workspaceID")
	}
	if _, ok := mgr.Status("", "ws-b"); ok {
		t.Error("mismatch must not register a job under either workspaceID")
	}
}

// TestAnalyzeJobManager_Start_NormalizesEmptyOptsWorkspaceID verifies that
// an empty opts.WorkspaceID is normalised to the workspaceID parameter
// rather than persisting a workspace_id="" job.
func TestAnalyzeJobManager_Start_NormalizesEmptyOptsWorkspaceID(t *testing.T) {
	runner := &stubAnalyzeRunner{entityCount: 1}
	mgr := NewAnalyzeJobManager(runner, fixedClock{t: time.Now()})

	view, created, err := mgr.Start(context.Background(), "ws-normalize", domainmap.ExtractOptions{})
	if err != nil || !created {
		t.Fatalf("Start: got created=%v err=%v, want true/nil", created, err)
	}
	if view.WorkspaceID != "ws-normalize" {
		t.Errorf("view.WorkspaceID: got %q, want %q", view.WorkspaceID, "ws-normalize")
	}
}
