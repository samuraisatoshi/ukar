package runbookforgeapp

import (
	"context"
	"fmt"
)

// RunbookHit is a discovered existing runbook similar to an intended op.
type RunbookHit struct {
	RunbookID string  `json:"runbook_id"`
	Title     string  `json:"title"`
	Score     float32 `json:"score"`
}

// RunbookIndex is the similarity-search read port over promoted runbooks,
// satisfied by an adapter wrapping the shared embedder + vector store under the
// "runbook" namespace (reusing the existing embedding index, not a new one).
type RunbookIndex interface {
	Search(ctx context.Context, workspaceID, query string, k int) ([]RunbookHit, error)
}

// RunbookIndexer is the write side: index a promoted runbook's op skeleton so a
// later intended op can discover it. Satisfied by the same adapter.
type RunbookIndexer interface {
	Index(ctx context.Context, workspaceID, runbookID, title, skeleton string) error
}

const defaultDiscoverK = 5

// DiscoveryService answers "is there already a runbook for this op?" by
// normalizing the intended op to the SAME secret-free skeleton used at capture
// time (so the query and the captured op share a vocabulary) and running a
// similarity search over promoted runbooks.
type DiscoveryService struct {
	index RunbookIndex
}

// NewDiscoveryService wires a DiscoveryService over the runbook similarity index.
func NewDiscoveryService(index RunbookIndex) *DiscoveryService {
	return &DiscoveryService{index: index}
}

// Discover returns promoted runbooks similar to intendedOp, most similar first.
// k<=0 falls back to defaultDiscoverK. An empty normalized op returns no hits
// (not an error) — there is simply nothing to match on.
func (s *DiscoveryService) Discover(ctx context.Context, workspaceID, intendedOp string, k int) ([]RunbookHit, error) {
	if k <= 0 {
		k = defaultDiscoverK
	}
	skeleton := Normalize(intendedOp)
	if skeleton == "" {
		return nil, nil
	}
	hits, err := s.index.Search(ctx, workspaceID, skeleton, k)
	if err != nil {
		return nil, fmt.Errorf("runbookforge: discover: %w", err)
	}
	return hits, nil
}
