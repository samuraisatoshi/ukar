// Package tipapp implements the application service for Tip aggregates.
// It orchestrates persistence via tip.TipRepository and async vector indexing
// via the RAGIndexer secondary port. This package must not import internal/infra.
package tipapp

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/tip"
)

// RAGIndexer is the secondary port through which TipService delegates vector
// indexing and semantic search. Implementations live in internal/infra and are
// wired at the composition root. All methods must be safe for concurrent use.
//
// The interface is intentionally narrow — three methods — so adapters that wrap
// ragapp.Service or any other embedding backend satisfy it with minimal ceremony.
type RAGIndexer interface {
	// Index upserts a single tip document into the vector store. docID is the
	// tip UUID; workspaceID scopes the embedding to a tenant.
	Index(ctx context.Context, docID, workspaceID, content string) error

	// Delete removes the tip document identified by docID from the vector store.
	// A missing document must be silently ignored (idempotent).
	Delete(ctx context.Context, docID string) error

	// Search returns the top-k tips for workspaceID most semantically similar to
	// query. Returns an empty slice (not an error) when no matches exist.
	Search(ctx context.Context, workspaceID, query string, k int) ([]tip.Tip, error)
}

// TipService is the application-layer orchestrator for Tip use cases.
// It keeps the domain invariants enforced by tip.TipRepository while
// enriching the pipeline with asynchronous RAG indexing.
type TipService struct {
	repo  tip.TipRepository
	rag   RAGIndexer
	onAdd func(context.Context, tip.Tip)
}

// SetOnAdd registers an optional best-effort callback invoked after Add persists a tip.
func (s *TipService) SetOnAdd(fn func(context.Context, tip.Tip)) { s.onAdd = fn }

// NewTipService constructs a TipService. Both repo and rag are required;
// passing nil causes a nil-pointer panic at first use (fail-fast).
func NewTipService(repo tip.TipRepository, rag RAGIndexer) *TipService {
	return &TipService{repo: repo, rag: rag}
}

// Add persists a Tip (idempotent — returns the existing tip on content-hash
// collision) and immediately fires an asynchronous goroutine to index the tip
// in the vector store. The method returns to the caller before indexing
// completes (fire-and-forget). Indexing failures are logged via slog and do not
// surface to the caller.
func (s *TipService) Add(ctx context.Context, t tip.Tip) (tip.Tip, error) {
	stored, err := s.repo.Add(ctx, t)
	if err != nil {
		return tip.Tip{}, fmt.Errorf("tip_service: add: %w", err)
	}
	if s.onAdd != nil {
		s.onAdd(ctx, stored)
	}

	go func() {
		if err := s.rag.Index(context.Background(), stored.ID, stored.WorkspaceID, stored.Content); err != nil {
			slog.Error("tip: rag index failed", "tip_id", stored.ID, "err", err)
			return
		}
		_ = s.repo.MarkRAGIndexed(context.Background(), stored.ID, time.Now().UTC())
	}()

	return stored, nil
}

// Update replaces a tip's content/category in place (preserving id/created_at) and
// re-indexes its RAG document so semantic search reflects the edit, instead of the
// delete-and-re-add workaround that mints a new id (CD-KB-TIP-CRUD). workspaceID scopes
// the update and the re-index. Returns tip.ErrNotFound / tip.ErrDuplicateContent from
// the repository. Re-index is best-effort: a failure is logged, the persisted edit stands.
func (s *TipService) Update(ctx context.Context, workspaceID, tipID, content string, category tip.Category) (tip.Tip, error) {
	t := tip.Tip{ID: tipID, WorkspaceID: workspaceID}
	if err := t.Update(content, category); err != nil {
		return tip.Tip{}, fmt.Errorf("tip_service: update: %w", err)
	}
	if err := s.repo.Update(ctx, t); err != nil {
		return tip.Tip{}, fmt.Errorf("tip_service: update: %w", err)
	}
	if err := s.rag.Index(ctx, tipID, workspaceID, content); err != nil {
		slog.Error("tip: rag re-index failed", "tip_id", tipID, "err", err)
	}
	return t, nil
}

// Delete removes the tip from the vector store first, then from the
// repository. A vector-store error is logged but does not abort the
// repository deletion — partial cleanup is preferable to leaving an
// orphaned repository row.
func (s *TipService) Delete(ctx context.Context, tipID string) error {
	if err := s.rag.Delete(ctx, tipID); err != nil {
		slog.Error("tip: rag delete failed", "tip_id", tipID, "err", err)
	}
	if err := s.repo.Delete(ctx, tipID); err != nil {
		return fmt.Errorf("tip_service: delete: %w", err)
	}
	return nil
}

// List returns all tips for workspaceID, optionally filtered by category.
// An empty category string returns tips of all categories.
func (s *TipService) List(ctx context.Context, workspaceID string, category tip.Category) ([]tip.Tip, error) {
	tips, err := s.repo.List(ctx, workspaceID, category)
	if err != nil {
		return nil, fmt.Errorf("tip_service: list: %w", err)
	}
	return tips, nil
}

// Search returns the top-k tips for workspaceID most semantically similar to
// query, delegating to the RAGIndexer secondary port.
func (s *TipService) Search(ctx context.Context, workspaceID, query string, k int) ([]tip.Tip, error) {
	tips, err := s.rag.Search(ctx, workspaceID, query, k)
	if err != nil {
		return nil, fmt.Errorf("tip_service: search: %w", err)
	}
	return tips, nil
}

// SessionLoad retrieves the top-k tips most relevant to workspaceID (using the
// workspace ID itself as the broad query) and formats them as a Markdown bullet
// list under the "## Workspace Tips" heading. Returns an empty string when no
// tips are indexed for the workspace.
func (s *TipService) SessionLoad(ctx context.Context, workspaceID string, k int) (string, error) {
	tips, err := s.rag.Search(ctx, workspaceID, workspaceID, k)
	if err != nil {
		return "", fmt.Errorf("tip_service: session_load: %w", err)
	}
	if len(tips) == 0 {
		return "", nil
	}
	var sb strings.Builder
	sb.WriteString("## Workspace Tips\n")
	for _, t := range tips {
		fmt.Fprintf(&sb, "- [%s] %s\n", t.Category, t.Content)
	}
	return sb.String(), nil
}

// maxWorkers caps the goroutine pool size used by BulkLoad.
const maxWorkers = 4

// BulkLoad adds a slice of Tips concurrently using a goroutine pool of at most
// maxWorkers workers. It distinguishes newly added tips from pre-existing ones
// (idempotent Add) by comparing the returned tip ID with the supplied tip ID:
// a differing ID means the repo returned the existing row (skipped).
//
// Returns the counts of added and skipped tips. The first error encountered
// is returned; partial progress is still counted.
func (s *TipService) BulkLoad(ctx context.Context, workspaceID string, tips []tip.Tip) (added, skipped int, err error) {
	type result struct {
		wasNew bool
		err    error
	}

	results := make(chan result, len(tips))
	sem := make(chan struct{}, maxWorkers)

	var wg sync.WaitGroup
	for _, t := range tips {

		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()

			stored, addErr := s.Add(ctx, t)
			if addErr != nil {
				results <- result{err: addErr}
				return
			}
			// A differing ID means the repo returned the existing row (duplicate).
			results <- result{wasNew: stored.ID == t.ID}
		}()
	}

	wg.Wait()
	close(results)

	for r := range results {
		if r.err != nil && err == nil {
			err = r.err
		}
		if r.wasNew {
			added++
		} else {
			skipped++
		}
	}
	return added, skipped, err
}
