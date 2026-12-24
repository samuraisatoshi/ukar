// Package guidefactory — review.go
// ReviewQueue is the THIRD stage of the Oracle guide-draft pipeline
// (EP-106 Wave 3, GF-T03): it lints a Draft's markdown with the real
// OracleChunker used by the indexing pipeline (never a reimplementation of
// its parsing rules) and keeps a pending_review -> approved|rejected queue
// for human/top-tier review. Nothing here indexes anything — indexing only
// happens after an explicit Approve, wired in the next stage (GF-T04).
package guidefactory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// ErrLintFailed is returned by Approve when the item's LintResult did not
// pass — a guide with a broken canonical format must be regenerated or
// corrected, never approved for indexing as-is.
var ErrLintFailed = errors.New("guidefactory: cannot approve a draft that failed lint")

// requiredChunkTypes are the chunk_type values OracleChunker.Chunk must
// produce from a draft's markdown for the canonical format to be complete:
// one overview section plus the four typed sections the rest of the oracle
// pipeline already knows how to parse (see draftSystemPrompt).
var requiredChunkTypes = []string{"overview", "parameters", "example", "errors", "antipatterns"}

// LintResult is the outcome of running the real OracleChunker over a
// Draft's markdown. Passed and Issues are derived purely from which
// chunk_type values the chunker actually produced — never an LLM guess.
type LintResult struct {
	Passed bool
	Issues []string
}

// ReviewStatus is the lifecycle state of a ReviewItem in the human/top-tier
// review queue.
type ReviewStatus string

const (
	StatusPendingReview ReviewStatus = "pending_review"
	StatusApproved      ReviewStatus = "approved"
	StatusRejected      ReviewStatus = "rejected"
)

// ReviewItem is one Draft waiting in (or resolved from) the review queue,
// carrying its lint outcome so a reviewer sees format problems up front.
type ReviewItem struct {
	ID           string
	Draft        Draft
	Lint         LintResult
	Status       ReviewStatus
	RejectReason string
}

// ReviewStore persists ReviewItems. It is a narrow, consumer-defined port —
// the Postgres implementation is wired in a later stage (GF-T04).
type ReviewStore interface {
	Save(ctx context.Context, item ReviewItem) error
	Get(ctx context.Context, id string) (ReviewItem, error)
	UpdateStatus(ctx context.Context, id string, status ReviewStatus, rejectReason string) error
	ListByStatus(ctx context.Context, status ReviewStatus) ([]ReviewItem, error)
}

// ReviewQueue lints drafts and manages their pending_review -> approved |
// rejected lifecycle. chunker is the domain rag.Chunker port — the
// composition root wires the real infra OracleChunker, mirroring how
// app/rag.Service.WithOracleChunker is wired, so this package never imports
// internal/infra directly.
type ReviewQueue struct {
	store   ReviewStore
	chunker rag.Chunker
}

// NewReviewQueue wires a ReviewQueue against store and chunker.
func NewReviewQueue(store ReviewStore, chunker rag.Chunker) *ReviewQueue {
	return &ReviewQueue{store: store, chunker: chunker}
}

// reviewIDSeq is a process-local monotonic counter. Combined with the tool
// name it produces a unique, collision-free ID without depending on
// wall-clock resolution or adding a uuid dependency.
var reviewIDSeq uint64

var reviewIDSlugReplacer = strings.NewReplacer(".", "-", "_", "-")

func newReviewID(toolName string) string {
	n := atomic.AddUint64(&reviewIDSeq, 1)
	return fmt.Sprintf("%s-%d", reviewIDSlugReplacer.Replace(toolName), n)
}

// lintDraft chunks draft.Markdown with the real OracleChunker (via the
// rag.Chunker port) and checks that every canonical chunk_type is present.
func lintDraft(chunker rag.Chunker, draft Draft) LintResult {
	chunks := chunker.Chunk(rag.Document{ID: draft.ToolName, Text: draft.Markdown})

	present := make(map[string]bool, len(chunks))
	for _, c := range chunks {
		present[c.Metadata["chunk_type"]] = true
	}

	var issues []string
	for _, want := range requiredChunkTypes {
		if present[want] {
			continue
		}
		if want == "overview" {
			issues = append(issues, "seção overview (sem sufixo) ausente")
			continue
		}
		issues = append(issues, fmt.Sprintf("seção -%s ausente", want))
	}

	return LintResult{Passed: len(issues) == 0, Issues: issues}
}

// Enqueue lints draft and persists a ReviewItem with Status pending_review
// ALWAYS — even when the lint fails, so a broken draft stays visible in the
// queue (with its issues attached) instead of being silently dropped.
func (q *ReviewQueue) Enqueue(ctx context.Context, draft Draft) (ReviewItem, error) {
	item := ReviewItem{
		ID:     newReviewID(draft.ToolName),
		Draft:  draft,
		Lint:   lintDraft(q.chunker, draft),
		Status: StatusPendingReview,
	}
	if err := q.store.Save(ctx, item); err != nil {
		return ReviewItem{}, fmt.Errorf("guidefactory: enqueue draft for %q: %w", draft.ToolName, err)
	}
	return item, nil
}

// Approve transitions id to approved. It refuses (ErrLintFailed) when the
// item's lint did not pass — the guide must be regenerated/corrected first.
func (q *ReviewQueue) Approve(ctx context.Context, id string) error {
	item, err := q.store.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("guidefactory: approve %q: %w", id, err)
	}
	if !item.Lint.Passed {
		return fmt.Errorf("%w: %q (issues: %v)", ErrLintFailed, id, item.Lint.Issues)
	}
	if err := q.store.UpdateStatus(ctx, id, StatusApproved, ""); err != nil {
		return fmt.Errorf("guidefactory: approve %q: %w", id, err)
	}
	return nil
}

// Reject transitions id to rejected with reason, regardless of lint outcome
// — a reviewer can reject correct-format content that is simply wrong.
func (q *ReviewQueue) Reject(ctx context.Context, id string, reason string) error {
	if err := q.store.UpdateStatus(ctx, id, StatusRejected, reason); err != nil {
		return fmt.Errorf("guidefactory: reject %q: %w", id, err)
	}
	return nil
}

// List returns every ReviewItem currently in status.
func (q *ReviewQueue) List(ctx context.Context, status ReviewStatus) ([]ReviewItem, error) {
	return q.store.ListByStatus(ctx, status)
}

