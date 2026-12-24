package ragapp

import (
	"context"
	"fmt"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"golang.org/x/sync/errgroup"
)

const (
	vaultEnrichThreshold = 0.70
	vaultEnrichMaxHits   = 3
)

// VaultHit is a single hit returned from the vault namespace during Search enrichment.
// Snippet holds the first 300 characters of the matched chunk text.
type VaultHit struct {
	Path    string  `json:"path"`
	Score   float64 `json:"score"`
	Snippet string  `json:"snippet"`
}

// SearchResult wraps the primary RAG results with optional vault enrichment.
// VaultHits is omitted from JSON when empty (omitempty).
type SearchResult struct {
	Results   []domrag.Result `json:"results"`
	VaultHits []VaultHit      `json:"vault_hits,omitempty"`
}

// SearchWithVaultHits runs the primary Search and a vault Search concurrently.
// Vault hits are filtered to score >= 0.70 and capped at vaultEnrichMaxHits (3).
// Any vault failure is silently discarded — the primary results are always returned.
func (s *Service) SearchWithVaultHits(ctx context.Context, workspaceID, query string, k int) (SearchResult, error) {
	var (
		mainResults  []domrag.Result
		vaultResults []domrag.Result
	)

	g, gctx := errgroup.WithContext(ctx)

	g.Go(func() error {
		var err error
		mainResults, err = s.Search(gctx, query, k)
		return err
	})

	g.Go(func() error {
		var err error
		// Fetch a wider pool than vaultEnrichMaxHits so the score filter has candidates.
		vaultResults, err = s.SearchVault(gctx, workspaceID, query, vaultEnrichMaxHits*3)
		if err != nil {
			// vault errors never block the primary response
			vaultResults = nil
		}
		return nil
	})

	if err := g.Wait(); err != nil {
		return SearchResult{}, fmt.Errorf("ragapp: search with vault hits: %w", err)
	}

	var hits []VaultHit
	for _, r := range vaultResults {
		if float64(r.Score) < vaultEnrichThreshold {
			continue
		}
		runes := []rune(r.Chunk.Text)
		if len(runes) > 300 {
			runes = runes[:300]
		}
		path := r.Chunk.Metadata["source"]
		if path == "" {
			path = r.Chunk.DocID
		}
		hits = append(hits, VaultHit{
			Path:    path,
			Score:   float64(r.Score),
			Snippet: string(runes),
		})
		if len(hits) >= vaultEnrichMaxHits {
			break
		}
	}

	return SearchResult{
		Results:   mainResults,
		VaultHits: hits,
	}, nil
}
