package vaultdedup

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// sequentialLister returns one page from pages per call, in order; a call
// past the last page returns an empty page (end of scan). Mutex-protected —
// a real ChunkLister is safe for concurrent use across workspace batches
// sharing one DedupJobManager (independent PG pool queries), and
// TestDedupJobManager_DifferentWorkspaces_RunConcurrently exercises exactly
// that with a single shared instance.
type sequentialLister struct {
	mu    sync.Mutex
	pages [][]domrag.Chunk
	calls int
	err   error
}

func (s *sequentialLister) ListVaultChunks(_ context.Context, _, _ string, _ int) ([]domrag.Chunk, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	if s.calls >= len(s.pages) {
		return nil, nil
	}
	p := s.pages[s.calls]
	s.calls++
	return p, nil
}

// blockingLister blocks ListVaultChunks until release is closed, then
// returns an empty page (job completes with zero seeds/proposals) — used to
// deterministically test Start's idempotency without relying on goroutine
// scheduling timing.
type blockingLister struct {
	release chan struct{}
}

func (b *blockingLister) ListVaultChunks(_ context.Context, _, _ string, _ int) ([]domrag.Chunk, error) {
	<-b.release
	return nil, nil
}

// fakeClock is a deterministic Clock for tests that assert on timestamps.
type fakeClock struct{ t time.Time }

func (f fakeClock) Now() time.Time { return f.t }

// fakeJudge returns a canned verdict (or error) for every call — tests don't
// need per-call variation for DedupJobManager's own logic (that variation is
// judge_test.go's concern). Mutex-protected: judgeNeedsJudgmentPairs calls
// JudgePair from multiple goroutines concurrently.
type fakeJudge struct {
	verdict JudgeVerdict
	err     error

	mu    sync.Mutex
	calls int
}

func (f *fakeJudge) JudgePair(_ context.Context, _ DedupProposal) (JudgeVerdict, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if f.err != nil {
		return JudgeVerdict{}, f.err
	}
	return f.verdict, nil
}

func (f *fakeJudge) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func waitForStatus(t *testing.T, mgr *DedupJobManager, jobID string, want DedupJobStatus) DedupJobView {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		v, ok := mgr.Status(jobID, "")
		if !ok {
			t.Fatalf("job %q not found", jobID)
		}
		if v.Status == want {
			return v
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for job %q to reach status %q, last seen %q", jobID, want, v.Status)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestDedupJobManager_StartIsIdempotentPerWorkspace(t *testing.T) {
	lister := &blockingLister{release: make(chan struct{})}
	engine := NewEngine(&fakeSearcher{byQuery: map[string][]domrag.Result{}}, 0.85)
	mgr := NewDedupJobManager(lister, engine, nil, nil)

	view1, created1 := mgr.Start(context.Background(), "WS1", 0)
	if !created1 {
		t.Fatalf("created = false on first Start, want true")
	}

	view2, created2 := mgr.Start(context.Background(), "WS1", 0)
	if created2 {
		t.Fatalf("created = true on second Start while first batch is running, want false")
	}
	if view2.JobID != view1.JobID {
		t.Fatalf("job_id = %q on second Start, want the running batch's %q", view2.JobID, view1.JobID)
	}

	close(lister.release)
	waitForStatus(t, mgr, view1.JobID, DedupJobDone)
}

func TestDedupJobManager_DifferentWorkspaces_RunConcurrently(t *testing.T) {
	lister := &sequentialLister{pages: [][]domrag.Chunk{{}}}
	engine := NewEngine(&fakeSearcher{byQuery: map[string][]domrag.Result{}}, 0.85)
	mgr := NewDedupJobManager(lister, engine, nil, nil)

	_, created1 := mgr.Start(context.Background(), "WS-A", 0)
	_, created2 := mgr.Start(context.Background(), "WS-B", 0)
	if !created1 || !created2 {
		t.Fatalf("expected both workspaces to start a fresh batch: created1=%v created2=%v", created1, created2)
	}
}

func TestDedupJobManager_PaginatesAcrossMultiplePages(t *testing.T) {
	chunkA := domrag.Chunk{ID: "a#0", DocID: "docA", Text: "conteudo a", Metadata: map[string]string{}}
	chunkB := domrag.Chunk{ID: "b#0", DocID: "docB", Text: "conteudo b", Metadata: map[string]string{}}
	chunkC := domrag.Chunk{ID: "c#0", DocID: "docC", Text: "conteudo c", Metadata: map[string]string{}}

	lister := &sequentialLister{pages: [][]domrag.Chunk{
		{chunkA, chunkB}, // full page (batchSize=2) -> lister asks for another page
		{chunkC},         // short page -> last page
	}}
	engine := NewEngine(&fakeSearcher{byQuery: map[string][]domrag.Result{}}, 0.85)
	mgr := NewDedupJobManager(lister, engine, nil, nil).WithBatchSize(2)

	view, _ := mgr.Start(context.Background(), "WS1", 0)
	final := waitForStatus(t, mgr, view.JobID, DedupJobDone)

	if final.Progress.ChunksScanned != 3 {
		t.Fatalf("chunks_scanned = %d, want 3", final.Progress.ChunksScanned)
	}
	if final.Progress.DocsScanned != 3 {
		t.Fatalf("docs_scanned = %d, want 3", final.Progress.DocsScanned)
	}
}

func TestDedupJobManager_ListerError_MarksFailed(t *testing.T) {
	lister := &sequentialLister{err: errors.New("pg: connection refused")}
	engine := NewEngine(&fakeSearcher{byQuery: map[string][]domrag.Result{}}, 0.85)
	mgr := NewDedupJobManager(lister, engine, nil, nil)

	view, _ := mgr.Start(context.Background(), "WS1", 0)
	final := waitForStatus(t, mgr, view.JobID, DedupJobFailed)

	if final.Error == "" {
		t.Fatalf("expected a non-empty Error on a failed job")
	}
}

// buildNeedsJudgmentSeeds returns a seed/candidate pair that Engine.Propose
// surfaces as exactly one needs_judgment=true proposal: different card_id,
// low containment, high embedding score (mirrors
// TestEngine_HighEmbeddingScoreNoStructuralConfirmation_NeedsJudgment in
// engine_test.go).
func buildNeedsJudgmentSeeds() (domrag.Chunk, *fakeSearcher) {
	seedText := "conteudo totalmente distinto do lado do seed sem sobreposicao"
	candText := "outro conteudo qualquer sem nenhuma relacao aparente com o anterior"

	seed := domrag.Chunk{ID: "docA#0", DocID: "docA", Text: seedText,
		Metadata: map[string]string{"card_id": "CD-500", "doc_class": "scope-doc"}}
	cand := domrag.Chunk{ID: "docB#0", DocID: "docB", Text: candText,
		Metadata: map[string]string{"card_id": "CD-600", "doc_class": "scope-doc"}}

	fs := &fakeSearcher{byQuery: map[string][]domrag.Result{
		seedText: {{Chunk: cand, Score: 0.9}},
	}}
	return seed, fs
}

func TestDedupJobManager_JudgeAppliesOnlyToNeedsJudgmentPairs(t *testing.T) {
	seed, fs := buildNeedsJudgmentSeeds()
	lister := &sequentialLister{pages: [][]domrag.Chunk{{seed}}}
	engine := NewEngine(fs, 0.85)
	judge := &fakeJudge{verdict: JudgeVerdict{Action: ActionDrop, Rationale: "julgado pelo fake"}}
	mgr := NewDedupJobManager(lister, engine, judge, nil)

	view, _ := mgr.Start(context.Background(), "WS1", 0)
	final := waitForStatus(t, mgr, view.JobID, DedupJobDone)

	if len(final.Proposals) != 1 {
		t.Fatalf("len(proposals) = %d, want 1: %+v", len(final.Proposals), final.Proposals)
	}
	p := final.Proposals[0]
	if p.NeedsJudgment {
		t.Fatalf("needs_judgment = true after judging, want false")
	}
	if p.AcaoSugerida != ActionDrop {
		t.Fatalf("acao_sugerida = %q, want %q (from the judge verdict)", p.AcaoSugerida, ActionDrop)
	}
	if p.SinalEstrutural != "llm_judgment" {
		t.Fatalf("sinal_estrutural = %q, want %q", p.SinalEstrutural, "llm_judgment")
	}
	if judge.calls != 1 {
		t.Fatalf("judge called %d times, want exactly 1", judge.calls)
	}
}

func TestDedupJobManager_JudgeEscalated_SignalReflectsIt(t *testing.T) {
	seed, fs := buildNeedsJudgmentSeeds()
	lister := &sequentialLister{pages: [][]domrag.Chunk{{seed}}}
	engine := NewEngine(fs, 0.85)
	judge := &fakeJudge{verdict: JudgeVerdict{Action: ActionKeep, Rationale: "na duvida, keep", Escalated: true}}
	mgr := NewDedupJobManager(lister, engine, judge, nil)

	view, _ := mgr.Start(context.Background(), "WS1", 0)
	final := waitForStatus(t, mgr, view.JobID, DedupJobDone)

	if final.Proposals[0].SinalEstrutural != "llm_judgment_escalated" {
		t.Fatalf("sinal_estrutural = %q, want %q", final.Proposals[0].SinalEstrutural, "llm_judgment_escalated")
	}
}

func TestDedupJobManager_JudgeFails_LeavesNeedsJudgmentTrueWithNote(t *testing.T) {
	seed, fs := buildNeedsJudgmentSeeds()
	lister := &sequentialLister{pages: [][]domrag.Chunk{{seed}}}
	engine := NewEngine(fs, 0.85)
	judge := &fakeJudge{err: errors.New("ollama: connection refused")}
	mgr := NewDedupJobManager(lister, engine, judge, nil)

	view, _ := mgr.Start(context.Background(), "WS1", 0)
	final := waitForStatus(t, mgr, view.JobID, DedupJobDone)

	p := final.Proposals[0]
	if !p.NeedsJudgment {
		t.Fatalf("needs_judgment = false after a failed judge call, want true (evidence must survive)")
	}
	if p.Rationale == "" {
		t.Fatalf("rationale must still be populated after a failed judge call")
	}
}

func TestDedupJobManager_NilJudge_LeavesNeedsJudgmentTrue(t *testing.T) {
	seed, fs := buildNeedsJudgmentSeeds()
	lister := &sequentialLister{pages: [][]domrag.Chunk{{seed}}}
	engine := NewEngine(fs, 0.85)
	mgr := NewDedupJobManager(lister, engine, nil, nil)

	view, _ := mgr.Start(context.Background(), "WS1", 0)
	final := waitForStatus(t, mgr, view.JobID, DedupJobDone)

	if !final.Proposals[0].NeedsJudgment {
		t.Fatalf("needs_judgment = false with a nil Judge, want true")
	}
}

func TestDedupJobManager_StatusByWorkspaceID_FallsBackToLatest(t *testing.T) {
	lister := &sequentialLister{pages: [][]domrag.Chunk{{}}}
	engine := NewEngine(&fakeSearcher{byQuery: map[string][]domrag.Result{}}, 0.85)
	mgr := NewDedupJobManager(lister, engine, nil, nil)

	view, _ := mgr.Start(context.Background(), "WS1", 0)
	waitForStatus(t, mgr, view.JobID, DedupJobDone)

	byWorkspace, ok := mgr.Status("", "WS1")
	if !ok {
		t.Fatalf("Status(\"\", workspaceID) not found")
	}
	if byWorkspace.JobID != view.JobID {
		t.Fatalf("job_id = %q via workspace fallback, want %q", byWorkspace.JobID, view.JobID)
	}
}

func TestDedupJobManager_StatusUnknownJobID_NotFound(t *testing.T) {
	engine := NewEngine(&fakeSearcher{byQuery: map[string][]domrag.Result{}}, 0.85)
	mgr := NewDedupJobManager(&sequentialLister{}, engine, nil, nil)

	if _, ok := mgr.Status("does-not-exist", ""); ok {
		t.Fatalf("Status() found a job for an unknown job_id")
	}
}

func TestDedupJobManager_UsesInjectedClock(t *testing.T) {
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	lister := &sequentialLister{pages: [][]domrag.Chunk{{}}}
	engine := NewEngine(&fakeSearcher{byQuery: map[string][]domrag.Result{}}, 0.85)
	mgr := NewDedupJobManager(lister, engine, nil, fakeClock{t: fixed})

	view, _ := mgr.Start(context.Background(), "WS1", 0)
	if !view.StartedAt.Equal(fixed) {
		t.Fatalf("started_at = %v, want %v", view.StartedAt, fixed)
	}
	final := waitForStatus(t, mgr, view.JobID, DedupJobDone)
	if !final.FinishedAt.Equal(fixed) {
		t.Fatalf("finished_at = %v, want %v", final.FinishedAt, fixed)
	}
}
