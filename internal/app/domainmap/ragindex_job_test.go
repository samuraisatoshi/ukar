package dmapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ── stubs for RAGIndexJobManager ─────────────────────────────────────────────

// stubIndexRunner implements ragIndexRunner for job tests.
type stubIndexRunner struct {
	// cooldownErr is returned by Cooldown when non-nil AND force is false —
	// mirrors the real RAGIndexService.Cooldown(workspaceID, force) contract.
	cooldownErr error
	// indexErr is returned by IndexAllWithProgress when non-nil.
	indexErr error
	// entities controls the number reported via onProgress.
	entities int
	// block, when non-nil, is received before indexing proceeds (for concurrency
	// tests). Send a struct{}{} to unblock.
	block chan struct{}
	// lastForce records the force value passed to the most recent Cooldown call.
	lastForce bool
	// extra is the part of the report the stub returns besides Indexed (the run's skip and
	// cleanup counters, also returned with an indexErr as a failed cleanup would).
	extra RAGIndexReport
}

func (s *stubIndexRunner) Cooldown(_ string, force bool) error {
	s.lastForce = force
	if force {
		return nil
	}
	return s.cooldownErr
}

func (s *stubIndexRunner) IndexAllWithProgress(
	_ context.Context,
	_ string,
	_ bool,
	onProgress func(indexed, total int),
) (RAGIndexReport, error) {
	if s.block != nil {
		<-s.block
	}
	if s.indexErr != nil {
		return s.extra, s.indexErr
	}
	n := s.entities
	if onProgress != nil {
		onProgress(0, n)
		for i := range n {
			onProgress(i+1, n)
		}
	}
	report := s.extra
	report.Indexed = n
	return report, nil
}

// entityReaderN returns a stubEntityReader pre-loaded with n synthetic entities.
func entityReaderN(n int) *stubEntityReader {
	ents := make([]domainmap.CodeEntity, n)
	for i := range ents {
		ents[i] = domainmap.CodeEntity{FQN: "pkg.E", WorkspaceID: "ws"}
	}
	return &stubEntityReader{entities: ents}
}

// waitDone blocks until the job's done channel is closed or the timeout elapses.
func waitDone(t *testing.T, job *ragIndexJob, timeout time.Duration) {
	t.Helper()
	select {
	case <-job.done:
	case <-time.After(timeout):
		t.Fatal("timed out waiting for job to finish")
	}
}

// jobByID returns the internal ragIndexJob for the given jobID (test helper).
func jobByID(m *RAGIndexJobManager, id string) *ragIndexJob {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.byJobID[id]
}

// TestJobTimeoutFor verifies backgroundJobTimeout scales with entity count
// for large workspaces instead of a fixed 30min ceiling (CD-RAG-INDEX-BATCH-TIMEOUT-FIX).
func TestJobTimeoutFor(t *testing.T) {
	if got := jobTimeoutFor(100); got != backgroundJobTimeout {
		t.Errorf("small workspace: expected floor %v, got %v", backgroundJobTimeout, got)
	}
	const large = 24256
	want := time.Duration(large) * perEntityTimeoutBudget
	if got := jobTimeoutFor(large); got != want {
		t.Errorf("large workspace: expected %v, got %v", want, got)
	}
	if got := jobTimeoutFor(large); got <= backgroundJobTimeout {
		t.Errorf("large workspace timeout %v must exceed the floor %v", got, backgroundJobTimeout)
	}
}

// ── tests ────────────────────────────────────────────────────────────────────

// TestRAGIndexJobManager_HappyPath verifies that a successful indexing run
// results in status=done, IndexedCount==Total==N.
func TestRAGIndexJobManager_HappyPath(t *testing.T) {
	const n = 5
	runner := &stubIndexRunner{entities: n}
	mgr := NewRAGIndexJobManager(runner, entityReaderN(n), fixedClock{t: time.Now()})

	view, created, err := mgr.Start(context.Background(), "ws-happy", false)
	if err != nil {
		t.Fatalf("Start: unexpected error: %v", err)
	}
	if !created {
		t.Fatal("expected created=true for a fresh job")
	}
	if view.Status != RAGIndexJobRunning {
		t.Fatalf("expected running, got %s", view.Status)
	}

	// Wait for the goroutine to finish.
	job := jobByID(mgr, view.JobID)
	waitDone(t, job, 5*time.Second)

	final, ok := mgr.Status(view.JobID, "")
	if !ok {
		t.Fatal("Status: job not found")
	}
	if final.Status != RAGIndexJobDone {
		t.Fatalf("expected done, got %s (err=%q)", final.Status, final.Error)
	}
	if final.IndexedCount != n {
		t.Fatalf("IndexedCount: want %d, got %d", n, final.IndexedCount)
	}
	if final.Total != n {
		t.Fatalf("Total: want %d, got %d", n, final.Total)
	}
	if final.FinishedAt.IsZero() {
		t.Fatal("FinishedAt must be non-zero after completion")
	}
}

// TestRAGIndexJobManager_ReportsWhatTheRunSkippedAndCleaned verifies the view carries the
// run's skip and cleanup counters, on success and on a failed run alike (a failed cleanup
// still tells how much it removed before it stopped).
func TestRAGIndexJobManager_ReportsWhatTheRunSkippedAndCleaned(t *testing.T) {
	extra := RAGIndexReport{SkippedOrphan: 40, DeletedStale: 123, MoreStale: true}

	ok := &stubIndexRunner{entities: 5, extra: extra}
	mgr := NewRAGIndexJobManager(ok, entityReaderN(5), fixedClock{t: time.Now()})
	view, _, err := mgr.Start(context.Background(), "ws-report", false)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitDone(t, jobByID(mgr, view.JobID), 5*time.Second)
	final, _ := mgr.Status(view.JobID, "")
	if final.Status != RAGIndexJobDone || final.SkippedOrphan != 40 || final.DeletedStale != 123 || !final.MoreStale {
		t.Fatalf("done view = %+v, want the report's counters", final)
	}

	failed := &stubIndexRunner{indexErr: errors.New("stale-document cleanup failed"), extra: extra}
	mgr2 := NewRAGIndexJobManager(failed, entityReaderN(5), fixedClock{t: time.Now()})
	view2, _, err := mgr2.Start(context.Background(), "ws-report-fail", false)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitDone(t, jobByID(mgr2, view2.JobID), 5*time.Second)
	final2, _ := mgr2.Status(view2.JobID, "")
	if final2.Status != RAGIndexJobFailed || final2.DeletedStale != 123 || final2.SkippedOrphan != 40 {
		t.Fatalf("failed view = %+v, want the counters kept next to the error", final2)
	}
}

// TestRAGIndexJobManager_Failure verifies that a runner error propagates to
// status=failed with the Error field populated.
func TestRAGIndexJobManager_Failure(t *testing.T) {
	indexErr := errors.New("ollama timeout")
	runner := &stubIndexRunner{indexErr: indexErr}
	mgr := NewRAGIndexJobManager(runner, entityReaderN(3), fixedClock{t: time.Now()})

	view, _, err := mgr.Start(context.Background(), "ws-fail", false)
	if err != nil {
		t.Fatalf("Start: unexpected error: %v", err)
	}

	job := jobByID(mgr, view.JobID)
	waitDone(t, job, 5*time.Second)

	final, _ := mgr.Status(view.JobID, "")
	if final.Status != RAGIndexJobFailed {
		t.Fatalf("expected failed, got %s", final.Status)
	}
	if final.Error == "" {
		t.Fatal("Error field must be populated on failure")
	}
	if final.FinishedAt.IsZero() {
		t.Fatal("FinishedAt must be set on failure")
	}
}

// TestRAGIndexJobManager_ConcurrentStartIdempotent verifies that a second
// Start call while a job is running returns the same JobID (no duplicate job).
func TestRAGIndexJobManager_ConcurrentStartIdempotent(t *testing.T) {
	block := make(chan struct{})
	runner := &stubIndexRunner{entities: 2, block: block}
	mgr := NewRAGIndexJobManager(runner, entityReaderN(2), fixedClock{t: time.Now()})

	first, created, err := mgr.Start(context.Background(), "ws-idem", false)
	if err != nil {
		t.Fatalf("first Start: %v", err)
	}
	if !created {
		t.Fatal("first Start: expected created=true")
	}

	// Second Start while the job is blocked (still running).
	second, created, err := mgr.Start(context.Background(), "ws-idem", false)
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
	job := jobByID(mgr, first.JobID)
	waitDone(t, job, 5*time.Second)

	final, _ := mgr.Status(first.JobID, "")
	if final.Status != RAGIndexJobDone {
		t.Fatalf("expected done after unblock, got %s", final.Status)
	}
}

// TestRAGIndexJobManager_CooldownBlocked verifies that ErrReindexRateLimited
// from Cooldown prevents job creation.
func TestRAGIndexJobManager_CooldownBlocked(t *testing.T) {
	runner := &stubIndexRunner{cooldownErr: domainmap.ErrReindexRateLimited}
	mgr := NewRAGIndexJobManager(runner, entityReaderN(0), fixedClock{t: time.Now()})

	_, _, err := mgr.Start(context.Background(), "ws-cooldown", false)
	if !errors.Is(err, domainmap.ErrReindexRateLimited) {
		t.Fatalf("expected ErrReindexRateLimited, got %v", err)
	}

	// No job should have been created.
	_, ok := mgr.Status("", "ws-cooldown")
	if ok {
		t.Fatal("no job must be registered when cooldown blocks Start")
	}
}

// TestRAGIndexJobManager_ForceBypassesCooldown verifies force=true starts a
// new job even when Cooldown would otherwise return ErrReindexRateLimited
// (CD-RAG-INDEX-FORCE-BYPASS-COOLDOWN).
func TestRAGIndexJobManager_ForceBypassesCooldown(t *testing.T) {
	runner := &stubIndexRunner{cooldownErr: domainmap.ErrReindexRateLimited, entities: 2}
	mgr := NewRAGIndexJobManager(runner, entityReaderN(2), fixedClock{t: time.Now()})

	view, created, err := mgr.Start(context.Background(), "ws-force", true)
	if err != nil {
		t.Fatalf("expected force=true to bypass the cooldown, got error: %v", err)
	}
	if !created {
		t.Fatal("expected created=true with force=true")
	}
	if !runner.lastForce {
		t.Fatal("expected Cooldown to be called with force=true")
	}

	job := jobByID(mgr, view.JobID)
	waitDone(t, job, 5*time.Second)
	final, _ := mgr.Status(view.JobID, "")
	if final.Status != RAGIndexJobDone {
		t.Fatalf("expected done, got %s (err=%q)", final.Status, final.Error)
	}
}

// TestRAGIndexJobManager_ForceStillIdempotentWhileRunning verifies force=true
// does NOT bypass the concurrent-job guard: a Start call while a job is
// already running for the workspace still returns created=false and the same
// JobID, even with force=true.
func TestRAGIndexJobManager_ForceStillIdempotentWhileRunning(t *testing.T) {
	block := make(chan struct{})
	runner := &stubIndexRunner{entities: 2, block: block}
	mgr := NewRAGIndexJobManager(runner, entityReaderN(2), fixedClock{t: time.Now()})

	first, created, err := mgr.Start(context.Background(), "ws-force-idem", false)
	if err != nil {
		t.Fatalf("first Start: %v", err)
	}
	if !created {
		t.Fatal("first Start: expected created=true")
	}

	second, created, err := mgr.Start(context.Background(), "ws-force-idem", true)
	if err != nil {
		t.Fatalf("second Start (force=true) while running: %v", err)
	}
	if created {
		t.Fatal("second Start with force=true: expected created=false while a job is already running")
	}
	if first.JobID != second.JobID {
		t.Fatalf("expected same JobID even with force=true, got %q vs %q", first.JobID, second.JobID)
	}

	close(block)
	waitDone(t, jobByID(mgr, first.JobID), 5*time.Second)
}
