package dmapp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// sequencedAnalyzeRunner returns one canned (Snapshot, error) per call, in
// call order, and records every Root it was invoked with — used to assert
// both the sequential execution order and that a ResolveError target never
// reaches Analyze at all.
type sequencedAnalyzeRunner struct {
	mu      sync.Mutex
	results []struct {
		snap domainmap.Snapshot
		err  error
	}
	calledRoots []string
}

func (s *sequencedAnalyzeRunner) Analyze(_ context.Context, opts domainmap.ExtractOptions) (domainmap.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := len(s.calledRoots)
	s.calledRoots = append(s.calledRoots, opts.Root)
	if idx >= len(s.results) {
		return domainmap.Snapshot{}, errors.New("sequencedAnalyzeRunner: unexpected extra call")
	}
	r := s.results[idx]
	return r.snap, r.err
}

// waitAnalyzeAllDone blocks until the batch reaches a terminal status or the
// timeout elapses.
func waitAnalyzeAllDone(t *testing.T, m *AnalyzeAllJobManager, jobID string, timeout time.Duration) AnalyzeAllJobView {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		view, ok := m.Status(jobID, "")
		if ok && view.Status == AnalyzeAllJobDone {
			return view
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for analyze-all batch to finish")
	return AnalyzeAllJobView{}
}

func TestAnalyzeAllJobManager_HappyPath_Sequential(t *testing.T) {
	runner := &sequencedAnalyzeRunner{results: []struct {
		snap domainmap.Snapshot
		err  error
	}{
		{snap: domainmap.Snapshot{EntityCount: 1, RelationCount: 1}},
		{snap: domainmap.Snapshot{EntityCount: 2, RelationCount: 2}},
	}}
	mgr := NewAnalyzeAllJobManager(runner, fixedClock{t: time.Now()})

	targets := []AnalyzeAllTarget{
		{Name: "root-a", Root: "/a"},
		{Name: "root-b", Root: "/b"},
	}
	view, created, err := mgr.Start(context.Background(), "ws-all-happy", targets)
	if err != nil || !created {
		t.Fatalf("expected created=true, err=nil for a fresh batch; got created=%v err=%v", created, err)
	}
	if view.Status != AnalyzeAllJobRunning {
		t.Fatalf("expected running, got %s", view.Status)
	}

	final := waitAnalyzeAllDone(t, mgr, view.JobID, 2*time.Second)
	if len(final.Results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(final.Results))
	}
	if final.Results[0].Name != "root-a" || final.Results[0].EntityCount != 1 {
		t.Errorf("unexpected first result: %+v", final.Results[0])
	}
	if final.Results[1].Name != "root-b" || final.Results[1].EntityCount != 2 {
		t.Errorf("unexpected second result: %+v", final.Results[1])
	}
	// Sequential, not concurrent: targets are analyzed in the given order.
	if len(runner.calledRoots) != 2 || runner.calledRoots[0] != "/a" || runner.calledRoots[1] != "/b" {
		t.Fatalf("expected sequential calls [/a /b], got %v", runner.calledRoots)
	}
	if final.FinishedAt.IsZero() {
		t.Fatal("FinishedAt must be non-zero after completion")
	}
}

// TestAnalyzeAllJobManager_PartialFailureIsolated verifies that one target
// failing does not abort the batch — the remaining targets still run and
// the failure is recorded per-target, mirroring handleAnalyzeAll's
// documented failure-isolation semantics.
func TestAnalyzeAllJobManager_PartialFailureIsolated(t *testing.T) {
	analyzeErr := errors.New("extractor: boom")
	runner := &sequencedAnalyzeRunner{results: []struct {
		snap domainmap.Snapshot
		err  error
	}{
		{err: analyzeErr},
		{snap: domainmap.Snapshot{EntityCount: 5, RelationCount: 4}},
	}}
	mgr := NewAnalyzeAllJobManager(runner, fixedClock{t: time.Now()})

	targets := []AnalyzeAllTarget{
		{Name: "bad-root", Root: "/bad"},
		{Name: "good-root", Root: "/good"},
	}
	view, _, _ := mgr.Start(context.Background(), "ws-all-partial", targets)
	final := waitAnalyzeAllDone(t, mgr, view.JobID, 2*time.Second)

	if len(final.Results) != 2 {
		t.Fatalf("expected 2 results despite one failure, got %d", len(final.Results))
	}
	if final.Results[0].Status != "error" || final.Results[0].Error == "" {
		t.Errorf("expected first result to be a recorded error, got %+v", final.Results[0])
	}
	if final.Results[1].Status != "ok" || final.Results[1].EntityCount != 5 {
		t.Errorf("expected second result to succeed despite the first failing, got %+v", final.Results[1])
	}
}

// TestAnalyzeAllJobManager_ResolveErrorSkipsAnalyze verifies that a target
// carrying a pre-computed ResolveError (e.g. confineRoot rejected it) never
// reaches Analyze — it is recorded as an error target directly.
func TestAnalyzeAllJobManager_ResolveErrorSkipsAnalyze(t *testing.T) {
	runner := &sequencedAnalyzeRunner{results: []struct {
		snap domainmap.Snapshot
		err  error
	}{
		{snap: domainmap.Snapshot{EntityCount: 1}},
	}}
	mgr := NewAnalyzeAllJobManager(runner, fixedClock{t: time.Now()})

	targets := []AnalyzeAllTarget{
		{Name: "bad-confine", ResolveError: "invalid or out-of-base root: ../escape"},
		{Name: "good-root", Root: "/good"},
	}
	view, _, _ := mgr.Start(context.Background(), "ws-all-resolve-err", targets)
	final := waitAnalyzeAllDone(t, mgr, view.JobID, 2*time.Second)

	if final.Results[0].Status != "error" || final.Results[0].Error != "invalid or out-of-base root: ../escape" {
		t.Errorf("expected ResolveError recorded verbatim, got %+v", final.Results[0])
	}
	if len(runner.calledRoots) != 1 || runner.calledRoots[0] != "/good" {
		t.Fatalf("expected Analyze called exactly once, for the good root only; got %v", runner.calledRoots)
	}
}

// TestAnalyzeAllJobManager_ConcurrentStartIdempotent verifies that a second
// Start call while a batch is running returns the same JobID (no duplicate
// batch, no lost work).
func TestAnalyzeAllJobManager_ConcurrentStartIdempotent(t *testing.T) {
	block := make(chan struct{})
	runner := &blockingAnalyzeRunner{block: block}
	mgr := NewAnalyzeAllJobManager(runner, fixedClock{t: time.Now()})

	targets := []AnalyzeAllTarget{{Name: "root-a", Root: "/a"}}

	first, created, err := mgr.Start(context.Background(), "ws-all-idem", targets)
	if err != nil || !created {
		t.Fatalf("first Start: expected created=true, err=nil; got created=%v err=%v", created, err)
	}

	second, created, err := mgr.Start(context.Background(), "ws-all-idem", targets)
	if err != nil || created {
		t.Fatalf("second Start: expected created=false, err=nil while batch is running; got created=%v err=%v", created, err)
	}
	if first.JobID != second.JobID {
		t.Fatalf("expected same JobID, got %q vs %q", first.JobID, second.JobID)
	}

	close(block)
	waitAnalyzeAllDone(t, mgr, first.JobID, 2*time.Second)
}

// TestAnalyzeAllJobManager_GlobalCap verifies the fleet cap: with
// maxConcurrent=1, a second workspace's batch is refused with ErrJobCapacity
// (and an empty view) while the first runs, and can start once it finishes.
func TestAnalyzeAllJobManager_GlobalCap(t *testing.T) {
	block := make(chan struct{})
	runner := &blockingAnalyzeRunner{block: block}
	mgr := NewAnalyzeAllJobManager(runner, fixedClock{t: time.Now()}).WithMaxConcurrent(1)

	targets := []AnalyzeAllTarget{{Name: "root-a", Root: "/a"}}

	viewA, createdA, err := mgr.Start(context.Background(), "ws-all-a", targets)
	if err != nil || !createdA {
		t.Fatalf("batch A must start; created=%v err=%v", createdA, err)
	}
	viewB, createdB, err := mgr.Start(context.Background(), "ws-all-b", targets)
	if !errors.Is(err, ErrJobCapacity) || createdB || viewB.JobID != "" {
		t.Fatalf("batch B must be refused with ErrJobCapacity and an empty view; got view=%+v created=%v err=%v", viewB, createdB, err)
	}
	if _, ok := mgr.Status("", "ws-all-b"); ok {
		t.Fatal("a refused batch must not be registered")
	}

	close(block)
	waitAnalyzeAllDone(t, mgr, viewA.JobID, 2*time.Second)

	if _, createdB2, err := mgr.Start(context.Background(), "ws-all-b", targets); err != nil || !createdB2 {
		t.Fatalf("batch B must start after A finished (cap freed); created=%v err=%v", createdB2, err)
	}
}

// TestAnalyzeAllJobManager_RunningWinsOverCapacity verifies precedence: a
// workspace that already has a running batch gets it back even at capacity.
func TestAnalyzeAllJobManager_RunningWinsOverCapacity(t *testing.T) {
	block := make(chan struct{})
	runner := &blockingAnalyzeRunner{block: block}
	mgr := NewAnalyzeAllJobManager(runner, fixedClock{t: time.Now()}).WithMaxConcurrent(1)
	targets := []AnalyzeAllTarget{{Name: "root-a", Root: "/a"}}

	first, created, err := mgr.Start(context.Background(), "ws-all-prec", targets)
	if err != nil || !created {
		t.Fatalf("first Start: created=%v err=%v", created, err)
	}
	again, created, err := mgr.Start(context.Background(), "ws-all-prec", targets)
	if err != nil || created || again.JobID != first.JobID {
		t.Fatalf("same workspace at capacity must get its running batch back; got view=%+v created=%v err=%v", again, created, err)
	}

	close(block)
	waitAnalyzeAllDone(t, mgr, first.JobID, 2*time.Second)
}

// TestAnalyzeAllJobManager_CapacityIsAtomic verifies that concurrent starts
// from different workspaces never exceed the cap: with one free slot exactly
// one start creates a batch and all others get ErrJobCapacity.
func TestAnalyzeAllJobManager_CapacityIsAtomic(t *testing.T) {
	block := make(chan struct{})
	runner := &blockingAnalyzeRunner{block: block}
	mgr := NewAnalyzeAllJobManager(runner, fixedClock{t: time.Now()}).WithMaxConcurrent(1)
	targets := []AnalyzeAllTarget{{Name: "root-a", Root: "/a"}}

	const starters = 32
	var created, refused atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < starters; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, ok, err := mgr.Start(context.Background(), fmt.Sprintf("ws-atomic-%d", i), targets)
			switch {
			case err == nil && ok:
				created.Add(1)
			case errors.Is(err, ErrJobCapacity):
				refused.Add(1)
			default:
				t.Errorf("unexpected outcome: created=%v err=%v", ok, err)
			}
		}(i)
	}
	wg.Wait()
	close(block)

	if created.Load() != 1 || refused.Load() != starters-1 {
		t.Fatalf("expected exactly 1 created and %d refused, got created=%d refused=%d", starters-1, created.Load(), refused.Load())
	}
}

// TestAnalyzeAllJobManager_StatusByWorkspace verifies lookup by workspaceID
// when jobID is empty, and that an unknown lookup returns (zero, false).
func TestAnalyzeAllJobManager_StatusByWorkspace(t *testing.T) {
	runner := &sequencedAnalyzeRunner{results: []struct {
		snap domainmap.Snapshot
		err  error
	}{{snap: domainmap.Snapshot{EntityCount: 1}}}}
	mgr := NewAnalyzeAllJobManager(runner, fixedClock{t: time.Now()})

	targets := []AnalyzeAllTarget{{Name: "root-a", Root: "/a"}}
	view, _, _ := mgr.Start(context.Background(), "ws-all-byws", targets)
	waitAnalyzeAllDone(t, mgr, view.JobID, 2*time.Second)

	got, ok := mgr.Status("", "ws-all-byws")
	if !ok {
		t.Fatal("Status by workspaceID: batch not found")
	}
	if got.JobID != view.JobID {
		t.Fatalf("JobID mismatch: want %q, got %q", view.JobID, got.JobID)
	}

	if _, ok := mgr.Status("no-such-id", ""); ok {
		t.Fatal("expected false for unknown jobID")
	}
	if _, ok := mgr.Status("", "no-such-ws"); ok {
		t.Fatal("expected false for unknown workspaceID")
	}
}

// blockingAnalyzeRunner blocks on Analyze until block is closed, then
// succeeds — used by concurrency/idempotency tests that need the goroutine
// held open.
type blockingAnalyzeRunner struct {
	block chan struct{}
}

func (b *blockingAnalyzeRunner) Analyze(_ context.Context, _ domainmap.ExtractOptions) (domainmap.Snapshot, error) {
	<-b.block
	return domainmap.Snapshot{EntityCount: 1}, nil
}
