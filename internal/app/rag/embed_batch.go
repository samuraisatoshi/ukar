package ragapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// embedBatchSize is the number of chunks embedded per backend call (EP-118
// W5). Sequential one-chunk-per-call embedding floods a single-slot embed
// backend and, for large document sets, pushes wall-clock time past caller
// timeouts — the confirmed root cause of CD-VAULT-REINDEX-EOF-DIAGNOSE's
// vault-reindex false-fail (subprocess finishes indexing, then gets
// SIGKILLed by the parent's timeout right at exit).
const embedBatchSize = 128

// embedChunksBatched embeds chunks in sub-batches of embedBatchSize per
// backend call instead of one call per chunk, building a vector.Embedding for
// each via build. Shared by IndexOracle and indexWithChunkerNS so the
// batching behavior is defined once instead of duplicated per caller.
func embedChunksBatched(ctx context.Context, embedder inference.Embedder, chunks []domrag.Chunk, build func(domrag.Chunk, []float32) vector.Embedding) ([]vector.Embedding, error) {
	items := make([]vector.Embedding, 0, len(chunks))
	for start := 0; start < len(chunks); start += embedBatchSize {
		end := start + embedBatchSize
		if end > len(chunks) {
			end = len(chunks)
		}
		batch := chunks[start:end]
		texts := make([]string, len(batch))
		for i, ch := range batch {
			texts[i] = ch.Text
		}
		vecs, err := embedder.EmbedBatch(ctx, texts)
		if err != nil {
			return nil, fmt.Errorf("ragapp: embed chunk batch [%d:%d]: %w", start, end, err)
		}
		for i, ch := range batch {
			items = append(items, build(ch, vecs[i]))
		}
	}
	return items, nil
}
