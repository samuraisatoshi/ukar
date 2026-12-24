package vaultdedup

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// buildManyNeedsJudgmentSeeds returns n seed chunks (each with its own
// distinct candidate, distinct card_id on both sides, low containment, high
// embedding score) — n independent needs_judgment=true pairs once run
// through Engine.Propose. Used by tests that need to saturate a worker pool
// with more than one pair in flight at once.
func buildManyNeedsJudgmentSeeds(n int) ([]domrag.Chunk, *fakeSearcher) {
	byQuery := map[string][]domrag.Result{}
	seeds := make([]domrag.Chunk, 0, n)
	for i := 0; i < n; i++ {
		seedText := fmt.Sprintf("conteudo distinto numero %d sem sobreposicao relevante", i)
		candText := fmt.Sprintf("outro conteudo numero %d sem relacao aparente com o anterior", i)
		seedDocID := fmt.Sprintf("docA%d", i)
		candDocID := fmt.Sprintf("docB%d", i)
		seed := domrag.Chunk{ID: seedDocID + "#0", DocID: seedDocID, Text: seedText,
			Metadata: map[string]string{"card_id": fmt.Sprintf("CD-%d", i*2), "doc_class": "scope-doc"}}
		cand := domrag.Chunk{ID: candDocID + "#0", DocID: candDocID, Text: candText,
			Metadata: map[string]string{"card_id": fmt.Sprintf("CD-%d", i*2+1), "doc_class": "scope-doc"}}
		seeds = append(seeds, seed)
		byQuery[seedText] = []domrag.Result{{Chunk: cand, Score: 0.9}}
	}
	return seeds, &fakeSearcher{byQuery: byQuery}
}

// blockingJudge simulates a real network-bound judge call: it blocks until
// ctx is done, then returns ctx.Err() — mirrors how inference.LocalInference
// implementations propagate HTTP request cancellation. inFlight tracks how
// many JudgePair calls are currently executing, letting tests detect
// goroutine leaks (a call that starts but never returns keeps inFlight
// non-zero forever) and worker-pool saturation (inFlight reaching the
// expected concurrency cap and never exceeding it).
type blockingJudge struct {
	inFlight int32
}

func (b *blockingJudge) JudgePair(ctx context.Context, _ DedupProposal) (JudgeVerdict, error) {
	atomic.AddInt32(&b.inFlight, 1)
	defer atomic.AddInt32(&b.inFlight, -1)
	<-ctx.Done()
	return JudgeVerdict{}, ctx.Err()
}

func (b *blockingJudge) inFlightCount() int {
	return int(atomic.LoadInt32(&b.inFlight))
}

// waitUntil polls cond every 2ms until it returns true or timeout elapses,
// failing the test on timeout.
func waitUntil(t *testing.T, timeout time.Duration, msg string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting: %s", msg)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// TestDedupJobManager_JudgesManyPairsConcurrently_NoRace exercises
// judgeNeedsJudgmentPairs' worker pool with more needs_judgment pairs than
// judgeConcurrency, verifying (under -race) that every pair still gets
// judged exactly once and none is lost or corrupted by concurrent writes to
// disjoint proposal indices — the fix for the production job where
// sequential judging left thousands of pairs stuck needs_judgment=true.
func TestDedupJobManager_JudgesManyPairsConcurrently_NoRace(t *testing.T) {
	const n = 20
	seeds, fs := buildManyNeedsJudgmentSeeds(n)
	lister := &sequentialLister{pages: [][]domrag.Chunk{seeds}}
	engine := NewEngine(fs, 0.85)
	judge := &fakeJudge{verdict: JudgeVerdict{Action: ActionKeep, Rationale: "julgado pelo fake"}}
	mgr := NewDedupJobManager(lister, engine, judge, nil)

	view, _ := mgr.Start(context.Background(), "WS1", 4)
	final := waitForStatus(t, mgr, view.JobID, DedupJobDone)

	if len(final.Proposals) != n {
		t.Fatalf("len(proposals) = %d, want %d", len(final.Proposals), n)
	}
	for _, p := range final.Proposals {
		if p.NeedsJudgment {
			t.Fatalf("proposal %+v still needs_judgment after concurrent judging", p)
		}
		if p.AcaoSugerida != ActionKeep {
			t.Fatalf("proposal %+v acao_sugerida = %q, want %q", p, p.AcaoSugerida, ActionKeep)
		}
	}
	if calls := judge.callCount(); calls != n {
		t.Fatalf("judge called %d times, want exactly %d", calls, n)
	}
}

func TestDedupJobManager_Cancel_UnknownJobID_NotFound(t *testing.T) {
	engine := NewEngine(&fakeSearcher{byQuery: map[string][]domrag.Result{}}, 0.85)
	mgr := NewDedupJobManager(&sequentialLister{}, engine, nil, nil)

	if _, ok := mgr.Cancel("does-not-exist"); ok {
		t.Fatalf("Cancel() ok = true for an unknown job_id, want false")
	}
}

func TestDedupJobManager_JudgeConcurrencyOverride_ClampedToMax(t *testing.T) {
	seeds, fs := buildManyNeedsJudgmentSeeds(10)
	lister := &sequentialLister{pages: [][]domrag.Chunk{seeds}}
	engine := NewEngine(fs, 0.85)
	judge := &blockingJudge{}
	mgr := NewDedupJobManager(lister, engine, judge, nil)

	// Request far more than maxJudgeConcurrency — must be silently clamped,
	// never granted verbatim (that's exactly how the Ollama-saturation
	// incident would recur).
	view, _ := mgr.Start(context.Background(), "WS1", 100)

	waitUntil(t, 2*time.Second, "judge worker pool to saturate at maxJudgeConcurrency",
		func() bool { return judge.inFlightCount() >= maxJudgeConcurrency })
	time.Sleep(20 * time.Millisecond) // give any excess worker a chance to start, if the clamp were broken
	if got := judge.inFlightCount(); got > maxJudgeConcurrency {
		t.Fatalf("inFlight = %d, want <= %d — judge_concurrency=100 was not clamped", got, maxJudgeConcurrency)
	}

	mgr.Cancel(view.JobID) // release the blocked workers so the job (and test) can finish
	waitForStatus(t, mgr, view.JobID, DedupJobCancelled)
}

func TestDedupJobManager_JudgeConcurrencyOverride_ZeroUsesManagerDefault(t *testing.T) {
	seeds, fs := buildManyNeedsJudgmentSeeds(10)
	lister := &sequentialLister{pages: [][]domrag.Chunk{seeds}}
	engine := NewEngine(fs, 0.85)
	judge := &blockingJudge{}
	mgr := NewDedupJobManager(lister, engine, judge, nil) // manager default: defaultJudgeConcurrency (2)

	view, _ := mgr.Start(context.Background(), "WS1", 0)

	waitUntil(t, 2*time.Second, "judge worker pool to saturate at the manager default",
		func() bool { return judge.inFlightCount() >= defaultJudgeConcurrency })
	time.Sleep(20 * time.Millisecond)
	if got := judge.inFlightCount(); got > defaultJudgeConcurrency {
		t.Fatalf("inFlight = %d, want <= %d (manager default judge concurrency)", got, defaultJudgeConcurrency)
	}

	mgr.Cancel(view.JobID)
	waitForStatus(t, mgr, view.JobID, DedupJobCancelled)
}

// TestDedupJobManager_CancelMidJudgment_PreservesProgressNoGoroutineLeak is
// CT-DEDUPFIX-2's AC3: cancel a batch while its judge worker pool is
// genuinely active (workers blocked mid-call, not merely queued), and verify
// (a) status becomes cancelled, (b) progress and the mechanically-computed
// proposals survive, and (c) every JudgePair goroutine actually returns —
// no leak — once cancellation propagates.
func TestDedupJobManager_CancelMidJudgment_PreservesProgressNoGoroutineLeak(t *testing.T) {
	const n = 10
	const concurrency = 3
	seeds, fs := buildManyNeedsJudgmentSeeds(n)
	lister := &sequentialLister{pages: [][]domrag.Chunk{seeds}}
	engine := NewEngine(fs, 0.85)
	judge := &blockingJudge{}
	mgr := NewDedupJobManager(lister, engine, judge, nil)

	view, _ := mgr.Start(context.Background(), "WS1", concurrency)

	waitUntil(t, 2*time.Second, "judge worker pool to saturate before cancelling",
		func() bool { return judge.inFlightCount() >= concurrency })

	cancelledView, ok := mgr.Cancel(view.JobID)
	if !ok {
		t.Fatalf("Cancel() ok = false, want true")
	}
	if cancelledView.JobID != view.JobID {
		t.Fatalf("Cancel() job_id = %q, want %q", cancelledView.JobID, view.JobID)
	}

	final := waitForStatus(t, mgr, view.JobID, DedupJobCancelled)

	if final.Progress.ChunksScanned != n {
		t.Fatalf("chunks_scanned = %d, want %d — scan progress must survive cancellation", final.Progress.ChunksScanned, n)
	}
	if len(final.Proposals) != n {
		t.Fatalf("len(proposals) = %d, want %d — mechanically-computed proposals must survive cancellation even though judging was interrupted", len(final.Proposals), n)
	}

	waitUntil(t, 2*time.Second, "no judge goroutines still in flight after cancellation settled",
		func() bool { return judge.inFlightCount() == 0 })
}

func TestDedupJobManager_Cancel_AlreadyDoneJob_Idempotent(t *testing.T) {
	lister := &sequentialLister{pages: [][]domrag.Chunk{{}}}
	engine := NewEngine(&fakeSearcher{byQuery: map[string][]domrag.Result{}}, 0.85)
	mgr := NewDedupJobManager(lister, engine, nil, nil)

	view, _ := mgr.Start(context.Background(), "WS1", 0)
	waitForStatus(t, mgr, view.JobID, DedupJobDone)

	got, ok := mgr.Cancel(view.JobID)
	if !ok {
		t.Fatalf("Cancel() ok = false for an already-done job, want true (idempotent no-op)")
	}
	if got.Status != DedupJobDone {
		t.Fatalf("status = %q after cancelling an already-done job, want it to stay %q", got.Status, DedupJobDone)
	}
}
