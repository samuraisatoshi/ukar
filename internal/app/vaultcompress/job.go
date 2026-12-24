
package vaultcompress

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/vaultops"
	"github.com/samuraisatoshi/ukar/internal/domain/vault"
	"github.com/google/uuid"
)

// compressJobTimeout bounds a single background compression batch — a
// generous ceiling for large vault folders, mirroring the fixed background-
// context ceiling AnalyzeAllJobManager uses (internal/app/domainmap).
const compressJobTimeout = 30 * time.Minute

// DocStatus is the per-document outcome of an analysis pass.
type DocStatus string

const (
	// DocOK means the document was analyzed; Items may still be empty.
	DocOK DocStatus = "ok"
	// DocSkipped means no card could be associated with the document (see
	// vaultops.DeriveCardID) — nothing to diff against, not a failure.
	DocSkipped DocStatus = "skipped"
	// DocError means reading or analyzing the document failed; Error holds
	// the reason.
	DocError DocStatus = "error"
)

// DocProposal is one document's aggregated S1+S2 compression proposal.
type DocProposal struct {
	Path   string
	CardID string
	Status DocStatus
	Error  string
	Items  []vaultops.ProposalItem
}

// CompressJobStatus is the lifecycle state of a background compression batch.
type CompressJobStatus string

const (
	CompressJobRunning CompressJobStatus = "running"
	CompressJobDone    CompressJobStatus = "done"
)

// CompressJobView is an immutable-by-convention snapshot of a background
// compression batch. Docs accumulates one entry per document as each
// finishes, so a caller polling mid-run sees partial progress.
type CompressJobView struct {
	JobID      string
	Folder     string
	Status     CompressJobStatus
	Docs       []DocProposal
	StartedAt  time.Time
	FinishedAt time.Time
}

// compressJob holds the mutable runtime state of a single background batch.
// All field mutations occur under mu.
type compressJob struct {
	mu   sync.Mutex
	view CompressJobView
}

func (j *compressJob) snapshot() CompressJobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	v := j.view
	v.Docs = append([]DocProposal(nil), j.view.Docs...)
	return v
}

// CompressJobManager runs vault_compress's S1+S2 analysis over every document
// in a folder in a single background goroutine per folder — the same
// one-goroutine-per-scope shape as AnalyzeAllJobManager (CD-726 /
// EP-118 W4). Documents run one at a time, in listing order; one running
// batch per folder at a time (idempotent Start): resubmitting
// vault.compress-async for a folder already running returns the existing
// job_id instead of starting a duplicate. Completed jobs stay resolvable by
// job_id indefinitely (no eviction), so polling -status after completion
// always returns the final, recoverable proposal.
type CompressJobManager struct {
	docs  DocReader
	judge NarrativeJudger
	clock Clock
	eng   *vaultops.Engine

	mu       sync.Mutex
	byFolder map[string]*compressJob
	byJobID  map[string]*compressJob
}

// NewCompressJobManager constructs a CompressJobManager. All arguments are
// required.
func NewCompressJobManager(docs DocReader, cards vaultops.CardReader, judge NarrativeJudger, clock Clock) *CompressJobManager {
	return &CompressJobManager{
		docs:     docs,
		judge:    judge,
		clock:    clock,
		eng:      vaultops.NewEngine(cards),
		byFolder: make(map[string]*compressJob),
		byJobID:  make(map[string]*compressJob),
	}
}

// Start lists every document in folder and enqueues a background batch
// analyzing each, returning the initial view plus created=true. If a batch
// for folder is already running, its current view is returned with
// created=false and no new batch is started.
func (m *CompressJobManager) Start(ctx context.Context, folder string) (CompressJobView, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, ok := m.byFolder[folder]; ok {
		if snap := existing.snapshot(); snap.Status == CompressJobRunning {
			return snap, false, nil
		}
	}

	docs, err := m.docs.ListDocuments(vault.ListDocumentsCmd{Folder: folder})
	if err != nil {
		return CompressJobView{}, false, fmt.Errorf("vaultcompress: list documents in %q: %w", folder, err)
	}

	job := &compressJob{view: CompressJobView{
		JobID:     uuid.NewString(),
		Folder:    folder,
		Status:    CompressJobRunning,
		StartedAt: m.clock.Now(),
	}}
	m.byFolder[folder] = job
	m.byJobID[job.view.JobID] = job

	go m.runJob(job, docs)

	return job.snapshot(), true, nil
}

// runJob analyzes every document sequentially in a goroutine fully decoupled
// from the HTTP request context — a fresh background context, bounded by
// compressJobTimeout. A document that fails is recorded as DocError and does
// NOT abort the remaining documents.
func (m *CompressJobManager) runJob(job *compressJob, docs []vault.VaultDocument) {
	bgCtx, cancel := context.WithTimeout(context.Background(), compressJobTimeout)
	defer cancel()

	for _, d := range docs {
		result := m.analyzeDoc(bgCtx, d.Path)
		job.mu.Lock()
		job.view.Docs = append(job.view.Docs, result)
		job.mu.Unlock()
	}

	job.mu.Lock()
	job.view.Status = CompressJobDone
	job.view.FinishedAt = m.clock.Now()
	job.mu.Unlock()
}

// analyzeDoc runs S1 (vaultops.Engine) then S2 (the narrative judge, one call
// per section S1's guardrail skipped) for a single document, returning the
// combined proposal.
func (m *CompressJobManager) analyzeDoc(ctx context.Context, path string) DocProposal {
	text, err := m.docs.ReadRaw(vault.ReadRawCmd{Path: path})
	if err != nil {
		return DocProposal{Path: path, Status: DocError, Error: err.Error()}
	}

	proposal, err := m.eng.Analyze(ctx, path, text)
	if err != nil {
		return DocProposal{Path: path, Status: DocError, Error: err.Error()}
	}
	if proposal.CardID == "" {
		return DocProposal{Path: path, Status: DocSkipped}
	}

	items := append([]vaultops.ProposalItem(nil), proposal.Items...)
	for _, sec := range vaultops.NarrativeSections(text) {
		verdict, _ := m.judge.Judge(ctx, sec) // NarrativeJudge.Judge never errors — see judge.go
		if verdict.Action != "compress" {
			continue
		}
		items = append(items, vaultops.ProposalItem{
			Heading: sec.Heading, StartLine: sec.StartLine, EndLine: sec.EndLine,
			Reason: vaultops.ReasonNarrativeCondense, Text: sec.Text, Replacement: verdict.Condensed,
			Evidence: vaultops.Evidence{CardID: proposal.CardID, Rationale: verdict.Rationale, OverlapScore: 1},
		})
	}

	return DocProposal{Path: path, CardID: proposal.CardID, Status: DocOK, Items: items}
}

// Status returns a snapshot of the requested batch.
//
// Lookup order:
//   - If jobID is non-empty, the job is looked up by its JobID.
//   - Otherwise, the last (or running) batch for folder is returned.
//
// Returns (zero, false) when no matching batch exists.
func (m *CompressJobManager) Status(jobID, folder string) (CompressJobView, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if jobID != "" {
		j, ok := m.byJobID[jobID]
		if !ok {
			return CompressJobView{}, false
		}
		return j.snapshot(), true
	}

	j, ok := m.byFolder[folder]
	if !ok {
		return CompressJobView{}, false
	}
	return j.snapshot(), true
}

