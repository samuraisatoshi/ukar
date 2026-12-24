package domainmap

import "context"

// Search-corpus reconcile: rules in 12-Scope-Docs/CD-RAGINDEX-ROOT-SCOPED-PRUNE.md (Decision 2).

// DocRevisionTag is the chunk tag that carries the revision of the document the chunk
// belongs to (EntityDoc.Revision).
const DocRevisionTag = "doc_rev"

// CorpusReconcileReport counts what one reconcile removed from the search corpus.
type CorpusReconcileReport struct {
	WorkspaceID string
	// Vanished counts chunks whose entity no longer exists.
	Vanished int64
	// StaleRevision counts chunks of entities that still exist but belong to another
	// document revision than the run wrote (the tail of a shorter document, or legacy chunks).
	StaleRevision int64
	// RevisionStatements is the number of set-based statements the revision cleanup ran:
	// at most one per CorpusRevisionBatch entities, never one per entity.
	RevisionStatements int
	// More is true when the removal of vanished chunks stopped at its per-run cap; run again.
	More bool
}

// Total is the number of chunks removed.
func (r CorpusReconcileReport) Total() int64 { return r.Vanished + r.StaleRevision }

// CorpusRevisionBatch is the number of entities one revision statement covers.
const CorpusRevisionBatch = 20_000

// CorpusReconciler cleans the search corpus of one workspace after a complete index run.
//
// revisions maps the FQN of every entity the run indexed to the revision of the document it
// wrote. For those entities, chunks of any other revision are removed. Entities the run did
// not index are left alone, except those that no longer exist, whose chunks are removed.
// Calling it with no revisions removes only the chunks of vanished entities.
type CorpusReconciler interface {
	ReconcileCorpus(ctx context.Context, workspaceID string, revisions map[string]string) (CorpusReconcileReport, error)
}
