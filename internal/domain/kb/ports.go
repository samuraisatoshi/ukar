package kb

import (
	"context"
	"time"
)

// KBRepository defines the persistence contract for KBEntry aggregates.
// All SQL implementations must be fully parameterised (OWASP SQL-injection
// prevention). Workspace scoping is an infrastructure concern injected at
// construction time; the domain model carries no workspace field on the repo
// methods that already receive a KBEntry with WorkspaceID set.
type KBRepository interface {
	// Add persists a new KBEntry and returns the stored entry (may carry
	// server-assigned timestamps or generated fields).
	Add(ctx context.Context, e KBEntry) (KBEntry, error)

	// Get retrieves a single KBEntry by its ID.
	// Returns ErrNotFound when no matching row exists.
	Get(ctx context.Context, id string) (KBEntry, error)

	// List returns entries filtered by workspaceID, optional status, and an
	// optional tag subset (tags @> filter — entry must carry ALL listed tags).
	// Passing an empty status or nil tags applies no filter on that dimension.
	List(ctx context.Context, workspaceID string, status KBStatus, tags []string) ([]KBEntry, error)

	// Update persists mutated fields of an existing entry.
	Update(ctx context.Context, e KBEntry) error

	// Delete removes an entry by ID.
	Delete(ctx context.Context, id string) error

	// Publish transitions the entry identified by id from draft to published.
	// Returns ErrInvalidTransition when the entry is not currently draft.
	Publish(ctx context.Context, id string) error

	// Deprecate transitions the entry identified by id from published to deprecated.
	// Returns ErrInvalidTransition when the entry is not currently published.
	Deprecate(ctx context.Context, id string) error

	// Search performs full-text search over problem + solution within a workspace.
	// Results are ranked by relevance descending.
	Search(ctx context.Context, workspaceID, query string) ([]KBEntry, error)

	// GetUnindexed returns up to limit entries whose rag_indexed_at is NULL,
	// scoped to workspaceID.
	GetUnindexed(ctx context.Context, workspaceID string, limit int) ([]KBEntry, error)

	// MarkRAGIndexed stamps rag_indexed_at on a single entry, signalling that it
	// has been embedded and inserted into the vector store.
	MarkRAGIndexed(ctx context.Context, id string, indexedAt time.Time) error
}
