package domainmap

import (
	"context"
	"fmt"
	"strings"

	domainmap "github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Workspace-scoped search: 12-Scope-Docs/CD-DOMAINMAP-RAG-SEARCH-WORKSPACE-FILTER.md (Decisions 4 and 5).

// queryEmbedder embeds the text of a query the way the corpus chunks were embedded.
type queryEmbedder interface {
	Embed(ctx context.Context, text string) ([]float32, error)
}

// RAGSearchAdapter implements domainmap.RAGQueryPort. It embeds the query and asks the corpus for the
// nearest chunks OF THE WORKSPACE: the workspace is a predicate of the search itself, so there is no
// overfetch and no filtering afterwards, and another workspace's size cannot starve the answer
// (SEC-R03: the workspace argument is the only source of truth).
// HybridQueryPort executes tenant-scoped hybrid search (vector + lexical + trigram + RRF).
type HybridQueryPort interface {
	SearchDomainMapHybrid(ctx context.Context, workspaceID, queryText string, queryVec []float32, k int) ([]domainmap.DomainMapSearchResult, error)
}

type RAGSearchAdapter struct {
	embedder queryEmbedder
	corpus   domainmap.CorpusSearcher
	hybrid   HybridQueryPort
}

// NewRAGSearchAdapter constructs a RAGSearchAdapter; both arguments are required.
func NewRAGSearchAdapter(embedder queryEmbedder, corpus domainmap.CorpusSearcher) *RAGSearchAdapter {
	return &RAGSearchAdapter{embedder: embedder, corpus: corpus}
}

// WithHybridSearcher enables SQL-level Hybrid RRF search (pgvector + tsvector + pg_trgm).
func (a *RAGSearchAdapter) WithHybridSearcher(hs HybridQueryPort) *RAGSearchAdapter {
	a.hybrid = hs
	return a
}

// QueryByWorkspace implements domainmap.RAGQueryPort.
func (a *RAGSearchAdapter) QueryByWorkspace(
	ctx context.Context,
	query, workspaceID string,
	k int,
) ([]domainmap.DomainMapSearchResult, error) {
	if strings.TrimSpace(workspaceID) == "" {
		return nil, fmt.Errorf("domainmap rag-search adapter: workspace_id is required")
	}
	vec, err := a.embedder.Embed(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("domainmap rag-search adapter: embed query: %w", err)
	}
	if a.hybrid != nil {
		out, herr := a.hybrid.SearchDomainMapHybrid(ctx, workspaceID, query, vec, k)
		if herr != nil {
			return nil, fmt.Errorf("domainmap rag-search adapter: hybrid: %w", herr)
		}
		return out, nil
	}
	hits, err := a.corpus.SearchCorpus(ctx, workspaceID, vec, k)
	if err != nil {
		return nil, fmt.Errorf("domainmap rag-search adapter: %w", err)
	}
	out := make([]domainmap.DomainMapSearchResult, 0, len(hits))
	for _, h := range hits {
		out = append(out, domainmap.DomainMapSearchResult{
			EntityID:    h.EntityID,
			WorkspaceID: workspaceID,
			Content:     h.Content,
			Score:       h.Score,
		})
	}
	return out, nil
}
