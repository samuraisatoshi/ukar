// Package ragapp — service_contract.go implements the canonical-contract RAG
// surface (EP-CONTRACT-GOV F1): IndexContract/SearchContract over a dedicated
// "contracts" namespace, split into its own file (alongside service.go) to
// keep each file under the repo's 550-line limit.
package ragapp

import (
	"context"
	"fmt"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// WithContractChunker sets a specialised chunker for canonical contract
// documents — call after NewService to override the default chunker for
// IndexContract.
func (s *Service) WithContractChunker(c domrag.Chunker) *Service {
	s.contractChunker = c
	return s
}

// IndexContract chunks, embeds, and stores docs in the "contracts" namespace
// of ownerWorkspaceID. Uses contractChunker when set (splits per H2
// section), otherwise falls back to the default chunker.
//
// Callers MUST re-submit the contract's FULL current document on every
// version change (not just a diff): chunk IDs are stable per section, so
// re-indexing overwrites every SURVIVING section's chunk in place via
// upsert-by-ID, refreshing its current_version metadata (card AC).
//
// Known limitation (same class accepted by IndexOracle's reindex, CD-1066):
// if a section is REMOVED between two versions (the document shrinks), that
// section's old chunk is NOT deleted — VectorStore has no delete-by-doc-id
// primitive today, only OracleStore's dedicated table does. The orphaned
// chunk keeps whatever current_version it last had until a wider cleanup
// mechanism lands. This does not affect sections that still exist: those are
// always fresh.
//
// Fails loudly (rather than reporting a silent success) when a non-empty
// document produces zero chunks — e.g. content with no H2 sections at all —
// since that would otherwise look like "indexed" while indexing nothing.
func (s *Service) IndexContract(ctx context.Context, ownerWorkspaceID string, docs ...domrag.Document) error {
	c := s.chunker
	if s.contractChunker != nil {
		c = s.contractChunker
	}
	for _, d := range docs {
		if d.Text != "" && len(c.Chunk(d)) == 0 {
			return fmt.Errorf("ragapp: contract document %q produced zero chunks (no H2 sections found in content)", d.ID)
		}
	}
	return s.indexWithChunkerNS(ctx, c, ownerWorkspaceID, "contracts", docs...)
}

// SearchContract embeds query and returns top-k chunks from the "contracts"
// namespace of ownerWorkspaceID, optionally narrowed to a single contractID.
// When contractID is non-empty, a wider candidate pool is fetched first and
// then filtered client-side on chunk metadata — mirroring the same
// pool-then-filter shape already used by SearchOracle's domain filter.
func (s *Service) SearchContract(ctx context.Context, ownerWorkspaceID, query string, k int, contractID string) ([]domrag.Result, error) {
	if query == "" {
		return nil, domrag.ErrEmptyText
	}
	vec, err := s.embedder.Embed(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("ragapp: embed contract query: %w", err)
	}
	pool := k
	if contractID != "" {
		pool = k * 10
		if pool < 50 {
			pool = 50
		}
	}
	matches, err := s.store.SearchInWorkspace(ctx, ownerWorkspaceID, "contracts", vec, pool)
	if err != nil {
		return nil, fmt.Errorf("ragapp: contract vector search: %w", err)
	}
	results := make([]domrag.Result, 0, len(matches))
	for _, m := range matches {
		if contractID != "" && m.Metadata["contract_id"] != contractID {
			continue
		}
		results = append(results, domrag.Result{Chunk: unpack(m), Score: m.Score})
		if len(results) == k {
			break
		}
	}
	return results, nil
}
