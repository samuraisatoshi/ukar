
package vaultcompress

import (
	"context"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/app/vaultops"
	"github.com/samuraisatoshi/ukar/internal/domain/vault"
)

// ErrJobNotFound is returned when a job_id does not identify a known batch.
var ErrJobNotFound = errors.New("vaultcompress: job not found")

// ErrJobNotDone is returned when Apply is called before the job's analysis
// finished (Status != done) — applying a partial, still-changing proposal is
// refused rather than risking a half-analyzed result.
var ErrJobNotDone = errors.New("vaultcompress: job is still running")

// ApplyResult is one document's outcome from an apply run.
type ApplyResult struct {
	Path         string
	Applied      bool
	ItemsApplied int
	Error        string
}

// ApplyJobResult aggregates ApplyResult across every document in a job's
// proposal that had items to apply.
type ApplyJobResult struct {
	JobID string
	Docs  []ApplyResult
}

// Applier applies a completed compression job's proposals to the vault. It
// NEVER writes to the vault outside of Apply — propose (CompressJobManager)
// only ever reads.
type Applier struct {
	jobs   *CompressJobManager
	reader DocReader
	writer DocWriter
	backup BackupCommitter
}

// NewApplier constructs an Applier. All arguments are required.
func NewApplier(jobs *CompressJobManager, reader DocReader, writer DocWriter, backup BackupCommitter) *Applier {
	return &Applier{jobs: jobs, reader: reader, writer: writer, backup: backup}
}

// Apply applies every document's proposal from the completed job jobID: for
// each document with items, it re-reads the document's CURRENT on-disk text
// (never the possibly-stale text captured at analysis time), commits that
// current text to git as a backup, computes the result via
// vaultops.ApplyProposal, and writes it back. Documents with Status != ok or
// zero items are left untouched. A document whose backup or write fails is
// recorded with its error and does NOT abort the remaining documents.
func (a *Applier) Apply(ctx context.Context, jobID string) (ApplyJobResult, error) {
	view, ok := a.jobs.Status(jobID, "")
	if !ok {
		return ApplyJobResult{}, ErrJobNotFound
	}
	if view.Status != CompressJobDone {
		return ApplyJobResult{}, ErrJobNotDone
	}

	result := ApplyJobResult{JobID: jobID}
	for _, doc := range view.Docs {
		if doc.Status != DocOK || len(doc.Items) == 0 {
			continue
		}
		result.Docs = append(result.Docs, a.applyDoc(ctx, jobID, doc))
	}
	return result, nil
}

func (a *Applier) applyDoc(ctx context.Context, jobID string, doc DocProposal) ApplyResult {
	text, err := a.reader.ReadRaw(vault.ReadRawCmd{Path: doc.Path})
	if err != nil {
		return ApplyResult{Path: doc.Path, Error: err.Error()}
	}

	msg := fmt.Sprintf("vault_compress backup before apply (job %s): %s", jobID, doc.Path)
	if err := a.backup.CommitBackup(ctx, doc.Path, msg); err != nil {
		return ApplyResult{Path: doc.Path, Error: fmt.Sprintf("backup commit failed: %v", err)}
	}

	newText := vaultops.ApplyProposal(text, doc.Items)
	if err := a.writer.WriteRaw(vault.WriteRawCmd{Path: doc.Path, Content: newText}); err != nil {
		return ApplyResult{Path: doc.Path, Error: fmt.Sprintf("write failed: %v", err)}
	}
	return ApplyResult{Path: doc.Path, Applied: true, ItemsApplied: len(doc.Items)}
}

