// Package handoffapp — EphemeralChunkSearcher implements handoff.ChunkSearcher
// (RLM pattern): it chunks a handoff's Content in memory and ranks chunks by
// cosine similarity to a question's embedding. Nothing is persisted — this is
// a per-call, isolated sub-computation, not a durable index.
package handoffapp

import (
	"context"
	"fmt"
	"math"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/handoff"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// EphemeralChunkSearcher implements handoff.ChunkSearcher using an
// inference.Embedder (for ranking) and a domrag.Chunker (for splitting) —
// both domain ports, injected at the composition root so this package stays
// infra-free.
type EphemeralChunkSearcher struct {
	embedder inference.Embedder
	chunker  domrag.Chunker
}

// NewEphemeralChunkSearcher constructs a searcher backed by embedder and
// chunker.
func NewEphemeralChunkSearcher(embedder inference.Embedder, chunker domrag.Chunker) *EphemeralChunkSearcher {
	return &EphemeralChunkSearcher{embedder: embedder, chunker: chunker}
}

// TopK splits text via the injected chunker, embeds every chunk in a single
// batch call (EmbedBatch — one backend round-trip regardless of chunk count),
// and ranks by cosine similarity to question. Returns the k highest-scoring
// chunks and the total chunk count.
func (s *EphemeralChunkSearcher) TopK(ctx context.Context, docID, text, question string, k int) ([]handoff.QueryChunk, int, error) {
	chunks := s.chunker.Chunk(domrag.Document{ID: docID, Text: text})
	if len(chunks) == 0 {
		return nil, 0, nil
	}

	texts := make([]string, len(chunks))
	for i, c := range chunks {
		texts[i] = c.Text
	}
	vectors, err := s.embedder.EmbedBatch(ctx, texts)
	if err != nil {
		return nil, 0, fmt.Errorf("chunk_searcher: embed chunks: %w", err)
	}
	qVec, err := s.embedder.Embed(ctx, question)
	if err != nil {
		return nil, 0, fmt.Errorf("chunk_searcher: embed question: %w", err)
	}

	scored := make([]handoff.QueryChunk, 0, len(chunks))
	for i, c := range chunks {
		if i >= len(vectors) || vectors[i] == nil {
			continue // fail-open per chunk, not per request
		}
		scored = append(scored, handoff.QueryChunk{
			Index: c.Index,
			Text:  c.Text,
			Score: cosine(qVec, vectors[i]),
		})
	}
	sort.Slice(scored, func(i, j int) bool { return scored[i].Score > scored[j].Score })
	if len(scored) > k {
		scored = scored[:k]
	}
	return scored, len(chunks), nil
}

func cosine(a, b []float32) float32 {
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return float32(dot / (math.Sqrt(na) * math.Sqrt(nb)))
}
