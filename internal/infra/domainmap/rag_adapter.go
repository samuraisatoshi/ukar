// Package domainmap provides infrastructure adapters for the domainmap bounded
// context. It bridges domain ports to concrete external dependencies (RAG store,
// vector DB, etc.) without leaking those dependencies into the domain or app layers.
package domainmap

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// RAGServiceAdapter wraps any implementation that can index domrag.Documents and
// satisfies domainmap.RAGSearchPort, so the app layer never depends on ragapp
// directly (Dependency Inversion Principle).
type RAGServiceAdapter struct {
	indexer ragDocIndexer
}

// ragDocIndexer is the minimal interface satisfied by *ragapp.Service.
type ragDocIndexer interface {
	Index(ctx context.Context, docs ...domrag.Document) error
	// IndexBatch behaves like Index but embeds in sub-batches via EmbedBatch,
	// upserting each sub-batch as soon as it is embedded (CD-RAG-INDEX-BATCH-TIMEOUT-FIX).
	IndexBatch(ctx context.Context, docs ...domrag.Document) error
}

// NewRAGServiceAdapter constructs a RAGServiceAdapter backed by indexer.
func NewRAGServiceAdapter(indexer ragDocIndexer) *RAGServiceAdapter {
	return &RAGServiceAdapter{indexer: indexer}
}

// IndexDoc implements domainmap.RAGSearchPort by converting the call to a
// domrag.Document and delegating to the underlying indexer.
func (a *RAGServiceAdapter) IndexDoc(ctx context.Context, id, content string, tags map[string]string) error {
	doc := domrag.Document{
		ID:       id,
		Source:   id,
		Text:     content,
		Metadata: tags,
	}
	return a.indexer.Index(ctx, doc)
}

// IndexDocsBatch implements domainmap.RAGSearchPort by converting docs to
// domrag.Documents and delegating to the underlying indexer's batched path.
func (a *RAGServiceAdapter) IndexDocsBatch(ctx context.Context, docs []domainmap.RAGIndexDoc) error {
	converted := make([]domrag.Document, len(docs))
	for i, d := range docs {
		converted[i] = domrag.Document{ID: d.ID, Source: d.ID, Text: d.Content, Metadata: d.Tags}
	}
	return a.indexer.IndexBatch(ctx, converted...)
}
