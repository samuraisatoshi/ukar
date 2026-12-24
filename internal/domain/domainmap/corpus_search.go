package domainmap

import "context"

// Workspace-scoped corpus search: rules in 12-Scope-Docs/CD-DOMAINMAP-RAG-SEARCH-WORKSPACE-FILTER.md.

// Metadata keys of a corpus chunk. CorpusEntityIDKey is the tag rag-index writes;
// CorpusChunkTextKey is the key the RAG service stores a chunk's text under (a test in the RAG
// service pins it to its own constant).
const (
	CorpusEntityIDKey  = "entity_id"
	CorpusChunkTextKey = "_text"
)

// CorpusHit is one chunk of the search corpus returned by a workspace-scoped search.
type CorpusHit struct {
	// EntityID is the FQN of the entity the chunk belongs to.
	EntityID string
	// Content is the chunk text.
	Content string
	// Score is the cosine similarity of the chunk to the query (higher is closer).
	Score float32
}

// CorpusSearcher returns the k chunks of workspaceID's corpus nearest to query, best first.
// The workspace is a predicate of the search itself, applied before the limit: chunks of other
// workspaces, and rows that are not domain-map chunks, are never candidates, whatever the
// size of the other workspaces. Fewer than k hits means the workspace has fewer than k chunks.
type CorpusSearcher interface {
	SearchCorpus(ctx context.Context, workspaceID string, query []float32, k int) ([]CorpusHit, error)
}
