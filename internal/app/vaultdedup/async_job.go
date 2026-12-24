package vaultdedup

import (
	"context"
	"fmt"
	"sync"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/google/uuid"
)

// Clock abstracts time.Now for deterministic tests — same shape as
// domainmap.Clock (internal/domain/domainmap), duplicated here so vaultdedup
// does not depend on that package for one method.
type Clock interface{ Now() time.Time }

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// DedupJobStatus is the lifecycle state of a background dedup batch.
type DedupJobStatus string

const (
	DedupJobRunning   DedupJobStatus = "running"
	DedupJobDone      DedupJobStatus = "done"
	DedupJobFailed    DedupJobStatus = "failed"
	DedupJobCancelled DedupJobStatus = "cancelled"
)

// DedupJobProgress reports coarse-grained progress while a batch scans the
// vault corpus — chunk and distinct-document counts, updated after every
// ChunkLister page (CT-DEDUP-2 AC1: "progresso por pasta/doc").
type DedupJobProgress struct {
	ChunksScanned int
	DocsScanned   int
}

// DedupJobView is an immutable-by-convention snapshot of a background dedup
// batch. Proposals accumulates only once the whole corpus has been scanned
// and matched (Engine.Propose needs the full seed set to dedupe pairs found
// from either side) — Progress is what a mid-run poll sees change.
type DedupJobView struct {
	JobID       string
	WorkspaceID string
	Status      DedupJobStatus
	Progress    DedupJobProgress
	Proposals   []DedupProposal
	Error       string
	StartedAt   time.Time
	FinishedAt  time.Time
}

// dedupJob holds the mutable runtime state of a single background batch. All
// view/cancelRequested mutations occur under mu (same shape as analyzeAllJob
// in internal/app/domainmap/analyze_all_job.go). judgeConcurrency and cancel
// are set once at creation (Start) and read-only afterwards except for
// cancel being invoked — safe to read without mu.
type dedupJob struct {
	mu              sync.Mutex
	view            DedupJobView
	cancelRequested bool

	judgeConcurrency int
	cancel           context.CancelFunc
}

func (j *dedupJob) snapshot() DedupJobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	v := j.view
	v.Proposals = append([]DedupProposal(nil), j.view.Proposals...)
	return v
}

// defaultListBatchSize is the ChunkLister page size — keeps memory and
// per-query cost bounded while a full vault scan (thousands of chunks)
// completes in a handful of round trips.
const defaultListBatchSize = 500

// defaultDedupJobTimeout bounds a single background batch's background
// context. Generous by design: a real corpus can surface thousands of
// needs_judgment pairs, each requiring a sequential-or-not LLM round trip in
// the judging phase (see judgeNeedsJudgmentPairs) — 30m (this constant's
// original value) was nowhere near enough for ~3775 pairs in one production
// run and left most of them permanently needs_judgment=true once the
// deadline hit mid-batch. Override via WithTimeout for a tighter bound.
const defaultDedupJobTimeout = 4 * time.Hour

// defaultJudgeConcurrency bounds how many DedupProposal pairs are judged
// concurrently by default (see judgeNeedsJudgmentPairs) — sequential judging
// of a large needs_judgment backlog is the other half of the same timeout
// problem defaultDedupJobTimeout's doc comment describes. Lowered from an
// original 8 to 2 (CD-VAULT-DEDUP-TOOL hotfix, CT-DEDUPFIX-2): concurrency 8
// saturated the local Ollama instance in production and stalled unrelated
// kanban tasks from OTHER sessions sharing the same model — a shared,
// scarce resource, not something vaultdedup can size for alone. Overridable
// per-request via vault.dedup-async's judge_concurrency field (validated,
// capped at maxJudgeConcurrency), or process-wide via WithJudgeConcurrency.
const defaultJudgeConcurrency = 2

// maxJudgeConcurrency is the hard ceiling on judge_concurrency, whether set
// via WithJudgeConcurrency or per-request — a caller cannot re-introduce the
// Ollama-saturation incident by asking for unbounded concurrency.
const maxJudgeConcurrency = 8

// DedupJobManager runs the vault-dedup pipeline (scan → match → LLM-judge) in
// a background goroutine per workspace, one running batch per workspace at a
// time (idempotent Start) — mirrors
// internal/app/domainmap.AnalyzeAllJobManager's contract exactly.
type DedupJobManager struct {
	lister           ChunkLister
	engine           *Engine
	judge            Judge // nil — needs_judgment pairs are left undecided
	clock            Clock
	batchSize        int
	timeout          time.Duration
	judgeConcurrency int

	mu          sync.Mutex
	running     int
	byWorkspace map[string]*dedupJob
	byJobID     map[string]*dedupJob
}

// NewDedupJobManager constructs a DedupJobManager. lister and engine must not
// be nil. judge may be nil (needs-judgment pairs are then returned
// undecided, same contract as Engine.Propose alone). clock nil defaults to
// the real wall clock.
func NewDedupJobManager(lister ChunkLister, engine *Engine, judge Judge, clock Clock) *DedupJobManager {
	if clock == nil {
		clock = realClock{}
	}
	return &DedupJobManager{
		lister:           lister,
		engine:           engine,
		judge:            judge,
		clock:            clock,
		batchSize:        defaultListBatchSize,
		timeout:          defaultDedupJobTimeout,
		judgeConcurrency: defaultJudgeConcurrency,
		byWorkspace:      make(map[string]*dedupJob),
		byJobID:          make(map[string]*dedupJob),
	}
}

// WithTimeout overrides the background context timeout for a whole batch
// (default defaultDedupJobTimeout, 4h). d <= 0 is a no-op. Returns the
// receiver for chaining.
func (m *DedupJobManager) WithTimeout(d time.Duration) *DedupJobManager {
	if d > 0 {
		m.timeout = d
	}
	return m
}

// WithJudgeConcurrency overrides the process-wide default for how many
// needs_judgment pairs are judged concurrently (default
// defaultJudgeConcurrency, 2). n <= 0 is a no-op; n is clamped to
// maxJudgeConcurrency regardless (see its doc comment). A per-Start
// judge_concurrency override takes precedence over this default for that
// one job. Returns the receiver for chaining.
func (m *DedupJobManager) WithJudgeConcurrency(n int) *DedupJobManager {
	if n > 0 {
		m.judgeConcurrency = clampJudgeConcurrency(n)
	}
	return m
}

// clampJudgeConcurrency floors to 1 and ceils to maxJudgeConcurrency.
func clampJudgeConcurrency(n int) int {
	if n < 1 {
		return 1
	}
	if n > maxJudgeConcurrency {
		return maxJudgeConcurrency
	}
	return n
}

// WithBatchSize overrides the ChunkLister page size (default
// defaultListBatchSize). n <= 0 is a no-op. Returns the receiver for
// chaining; primarily useful in tests that need pagination to span more
// than one page without a multi-thousand-chunk fixture.
func (m *DedupJobManager) WithBatchSize(n int) *DedupJobManager {
	if n > 0 {
		m.batchSize = n
	}
	return m
}

// Start enqueues a background dedup batch for workspaceID and returns the
// initial view plus created=true. Idempotent: if a batch for workspaceID is
// already running, its existing view is returned with created=false and no
// new batch starts — a caller resubmitting vault.dedup-async before the
// previous run finished never duplicates work.
//
// judgeConcurrency overrides m.judgeConcurrency for THIS job only; <= 0
// means "use the manager default". Either way the resolved value is clamped
// to [1, maxJudgeConcurrency] (clampJudgeConcurrency) — Start is the
// programmatic entry point, so it re-validates defensively even though the
// HTTP layer (vault.dedup-async's judge_concurrency field) already rejects
// out-of-range values with 400 before ever calling this.
func (m *DedupJobManager) Start(ctx context.Context, workspaceID string, judgeConcurrency int) (DedupJobView, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, ok := m.byWorkspace[workspaceID]; ok {
		if snap := existing.snapshot(); snap.Status == DedupJobRunning {
			return snap, false
		}
	}

	resolvedConcurrency := m.judgeConcurrency
	if judgeConcurrency > 0 {
		resolvedConcurrency = judgeConcurrency
	}
	resolvedConcurrency = clampJudgeConcurrency(resolvedConcurrency)

	// The background context (and its cancel func) are created HERE, not in
	// runJob, so job.cancel is available to Cancel() the instant Start
	// returns — no window where a caller could race Cancel() against a
	// job.cancel that hasn't been set yet.
	bgCtx, cancel := context.WithTimeout(context.Background(), m.timeout)

	job := &dedupJob{
		view: DedupJobView{
			JobID:       uuid.NewString(),
			WorkspaceID: workspaceID,
			Status:      DedupJobRunning,
			StartedAt:   m.clock.Now(),
		},
		judgeConcurrency: resolvedConcurrency,
		cancel:           cancel,
	}
	m.byWorkspace[workspaceID] = job
	m.byJobID[job.view.JobID] = job
	m.running++

	go m.runJob(job, bgCtx)

	return job.snapshot(), true
}

// Cancel requests cancellation of the batch identified by jobID. Returns
// ok=false only when jobID is unknown. Cancelling an already-finished batch
// (done/failed/cancelled) is a harmless no-op — Cancel is idempotent.
// Progress scanned so far and any proposals already computed/judged before
// cancellation took effect remain in the returned view and stay retrievable
// via Status: cancellation stops future work, it never discards results
// already produced (CD-VAULT-DEDUP-TOOL, CT-DEDUPFIX-2 AC2).
func (m *DedupJobManager) Cancel(jobID string) (DedupJobView, bool) {
	m.mu.Lock()
	job, ok := m.byJobID[jobID]
	m.mu.Unlock()
	if !ok {
		return DedupJobView{}, false
	}

	job.mu.Lock()
	stillRunning := job.view.Status == DedupJobRunning
	if stillRunning {
		job.cancelRequested = true
	}
	cancel := job.cancel
	job.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	return job.snapshot(), true
}

// Status returns the current snapshot of a batch, preferring an exact jobID
// match; when jobID is empty it falls back to the latest batch for
// workspaceID (same convention as AnalyzeAllJobManager.Status).
func (m *DedupJobManager) Status(jobID, workspaceID string) (DedupJobView, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if jobID != "" {
		if j, ok := m.byJobID[jobID]; ok {
			return j.snapshot(), true
		}
		return DedupJobView{}, false
	}
	if j, ok := m.byWorkspace[workspaceID]; ok {
		return j.snapshot(), true
	}
	return DedupJobView{}, false
}

// runJob executes the full pipeline using bgCtx (created by Start, bounded
// by m.timeout and cancellable via Cancel/job.cancel). A lister/engine
// failure — including bgCtx expiring or being cancelled mid-scan/match —
// marks the job Failed or Cancelled with the error recorded; it never
// panics or leaves the job stuck Running.
func (m *DedupJobManager) runJob(job *dedupJob, bgCtx context.Context) {
	// job.cancel releases bgCtx's timer resources. Calling it here on every
	// exit path (not only from Cancel()) matters: without it, a normally-
	// completed job would leak its timeout timer for up to m.timeout (4h)
	// after finishing — cancel is idempotent, safe to call again if Cancel()
	// already invoked it.
	defer job.cancel()

	defer func() {
		m.mu.Lock()
		m.running--
		m.mu.Unlock()
	}()

	seeds, err := m.loadAllSeeds(bgCtx, job)
	if err != nil {
		m.finishWithError(job, fmt.Errorf("vaultdedup: list vault chunks: %w", err))
		return
	}

	proposals, err := m.engine.Propose(bgCtx, job.view.WorkspaceID, seeds)
	if err != nil {
		m.finishWithError(job, err)
		return
	}

	if m.judge != nil {
		m.judgeNeedsJudgmentPairs(bgCtx, job.judgeConcurrency, proposals)
	}

	job.mu.Lock()
	job.view.Proposals = proposals
	if job.cancelRequested {
		job.view.Status = DedupJobCancelled
	} else {
		job.view.Status = DedupJobDone
	}
	job.view.FinishedAt = m.clock.Now()
	job.mu.Unlock()
}

// judgeNeedsJudgmentPairs runs Judge.JudgePair over every needs_judgment
// proposal with up to concurrency workers running at once (the job's own
// resolved judgeConcurrency — see Start's doc comment — never m.judgeConcurrency
// directly, since a per-request override may differ from the manager
// default). A real corpus can surface thousands of needs_judgment pairs;
// judging them one at a time serially can take hours and blow past any
// reasonable job timeout — root cause of a production run where
// dedupJobTimeout (formerly a fixed 30m) expired mid-batch and left ~3125 of
// ~3775 needs_judgment pairs permanently undecided. Concurrency itself was
// ALSO too high (8): it saturated the shared local Ollama instance and
// stalled unrelated tasks from other sessions — default lowered to 2, hard
// max 8 (CT-DEDUPFIX-2). ctx cancellation (job.cancel, e.g. via
// DedupJobManager.Cancel) unblocks in-flight and queued JudgePair calls
// promptly — each one fails fast with ctx's error, recorded like any other
// transient judge failure (needs_judgment stays true, Rationale notes it),
// and this function returns as soon as the last in-flight worker does, with
// no leaked goroutines. Each worker only ever writes to its OWN index of
// proposals, so this is race-free without a mutex: concurrent writes to
// disjoint slice elements never race under the Go memory model.
func (m *DedupJobManager) judgeNeedsJudgmentPairs(ctx context.Context, concurrency int, proposals []DedupProposal) {
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for i := range proposals {
		if !proposals[i].NeedsJudgment {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()

			verdict, jerr := m.judge.JudgePair(ctx, proposals[i])
			if jerr != nil {
				// A transient LLM failure must not lose the mechanical
				// evidence already gathered for this pair — leave
				// needs_judgment=true and note the failure in Rationale so a
				// later retry/manual review sees why it is still undecided.
				proposals[i].Rationale = fmt.Sprintf("%s (julgamento LLM falhou: %v)", proposals[i].Rationale, jerr)
				return
			}
			proposals[i].AcaoSugerida = verdict.Action
			proposals[i].Rationale = verdict.Rationale
			proposals[i].NeedsJudgment = false
			if verdict.Escalated {
				proposals[i].SinalEstrutural = "llm_judgment_escalated"
			} else {
				proposals[i].SinalEstrutural = "llm_judgment"
			}
		}(i)
	}
	wg.Wait()
}

// loadAllSeeds paginates ChunkLister to completion (keyset by ID, batchSize
// per page), updating job.view.Progress after every page so a mid-run poll
// sees chunks/docs scanned so far. A page shorter than batchSize signals the
// end of the corpus.
func (m *DedupJobManager) loadAllSeeds(ctx context.Context, job *dedupJob) ([]domrag.Chunk, error) {
	var all []domrag.Chunk
	seenDocs := make(map[string]bool)
	afterID := ""
	for {
		batch, err := m.lister.ListVaultChunks(ctx, job.view.WorkspaceID, afterID, m.batchSize)
		if err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		all = append(all, batch...)
		for _, c := range batch {
			seenDocs[docKey(c)] = true
		}
		afterID = batch[len(batch)-1].ID

		job.mu.Lock()
		job.view.Progress.ChunksScanned = len(all)
		job.view.Progress.DocsScanned = len(seenDocs)
		job.mu.Unlock()

		if len(batch) < m.batchSize {
			break // last page
		}
	}
	return all, nil
}

// finishWithError marks job Failed with err recorded — unless cancellation
// was requested for it, in which case the failure is exactly the expected
// side effect of ctx being cancelled (e.g. "context canceled" bubbling up
// from ListVaultChunks/Propose mid-scan), so the job is marked Cancelled
// instead and no scary Error is recorded.
func (m *DedupJobManager) finishWithError(job *dedupJob, err error) {
	job.mu.Lock()
	if job.cancelRequested {
		job.view.Status = DedupJobCancelled
	} else {
		job.view.Status = DedupJobFailed
		job.view.Error = err.Error()
	}
	job.view.FinishedAt = m.clock.Now()
	job.mu.Unlock()
}
