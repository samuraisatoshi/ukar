package tip

import (
	"context"
	"time"
)

// TipRepository is the port that infrastructure adapters must implement to
// persist and retrieve Tip aggregates. All methods are workspace-scoped.
//
// Add performs an upsert: on conflict (workspace_id, content_hash) the existing
// row is returned unchanged rather than raising an error. This allows callers to
// treat duplicate submissions as idempotent.
type TipRepository interface {
	// Add inserts a new Tip or, on content-hash collision, returns the existing one.
	Add(ctx context.Context, t Tip) (Tip, error)

	// List returns all tips for workspaceID. If category is non-empty only tips
	// matching that category are returned.
	List(ctx context.Context, workspaceID string, category Category) ([]Tip, error)

	// Update replaces content/category for the tip identified by t.ID within t.WorkspaceID,
	// preserving id/created_at. Returns ErrNotFound when the row is absent and
	// ErrDuplicateContent when the new content collides with another tip in the workspace.
	Update(ctx context.Context, t Tip) error

	// Delete removes the tip identified by tipID. A missing row is silently ignored.
	Delete(ctx context.Context, tipID string) error

	// GetUnindexed returns up to limit tips for workspaceID that have not yet
	// been indexed into the RAG vector store (rag_indexed_at IS NULL).
	GetUnindexed(ctx context.Context, workspaceID string, limit int) ([]Tip, error)

	// MarkRAGIndexed records the moment a tip was successfully indexed.
	MarkRAGIndexed(ctx context.Context, tipID string, indexedAt time.Time) error
}
