package ragapp

import (
	"context"
	"fmt"
	"strings"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// indexBatchSize mirrors IndexOracle (EP-118 W5): one EmbedBatch call per
// ~128 chunks instead of one per chunk, so a large reindex stops flooding a
// single-slot local embed backend (CD-RAG-INDEX-BATCH-TIMEOUT-FIX).
const indexBatchSize = 128

// embedRetryBackoff bounds retries around a single EmbedBatch call to 3
// attempts so a transient timeout under load doesn't abort an entire large
// reindex, while a persistent failure (e.g. bad model name) still surfaces
// after ~13s instead of retrying forever.
var embedRetryBackoff = []time.Duration{time.Second, 3 * time.Second, 9 * time.Second}

// IndexBatch behaves like Index but embeds chunks in sub-batches of
// indexBatchSize via EmbedBatch, upserting each sub-batch into the store as
// soon as it is embedded. A failure on sub-batch N (after retries) returns an
// error but leaves sub-batches 1..N-1 durably persisted — a caller retrying
// the whole run only re-embeds what didn't make it in, since upserts are
// idempotent by chunk ID.
func (s *Service) IndexBatch(ctx context.Context, docs ...domrag.Document) error {
	var allChunks []domrag.Chunk
	for _, doc := range docs {
		allChunks = append(allChunks, s.chunker.Chunk(doc)...)
	}
	if len(allChunks) == 0 {
		return nil
	}

	for start := 0; start < len(allChunks); start += indexBatchSize {
		end := start + indexBatchSize
		if end > len(allChunks) {
			end = len(allChunks)
		}
		batch := allChunks[start:end]

		texts := make([]string, len(batch))
		for i, ch := range batch {
			texts[i] = ch.Text
		}
		vecs, err := s.embedBatchWithRetry(ctx, texts)
		if err != nil {
			return fmt.Errorf("ragapp: embed batch [%d:%d]: %w", start, end, err)
		}

		embs := make([]vector.Embedding, len(batch))
		for i, ch := range batch {
			embs[i] = vector.Embedding{ID: ch.ID, WorkspaceID: ch.Metadata["workspace_id"], Namespace: "code", Vector: vecs[i], Metadata: pack(ch)}
		}
		if err := s.store.Upsert(ctx, embs...); err != nil {
			return fmt.Errorf("ragapp: upsert batch [%d:%d]: %w", start, end, err)
		}
	}
	return nil
}

// embedBatchWithRetry calls EmbedBatch, retrying with backoff on transient
// errors (e.g. embed backend timeout under load) up to len(embedRetryBackoff)
// extra times.
func (s *Service) embedBatchWithRetry(ctx context.Context, texts []string) ([][]float32, error) {
	var lastErr error
	for attempt := 0; ; attempt++ {
		vecs, err := s.embedder.EmbedBatch(ctx, texts)
		if err == nil {
			return vecs, nil
		}
		lastErr = err
		if attempt >= len(embedRetryBackoff) {
			return nil, lastErr
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(embedRetryBackoff[attempt]):
		}
	}
}

// SearchHybrid runs tenant-scoped hybrid search (vector + full-text + trigram + RRF).
// Rejects empty workspaceID (fail-closed) and falls back to SearchInWorkspace when
// the backing store does not implement vector.HybridSearcher.
func (s *Service) SearchHybrid(
	ctx context.Context,
	workspaceID, namespace, query string,
	metaFilter map[string]string,
	k int,
) ([]domrag.Result, error) {
	ws := strings.TrimSpace(workspaceID)
	if ws == "" {
		return nil, vector.ErrEmptyWorkspace
	}
	if strings.TrimSpace(query) == "" {
		return nil, domrag.ErrEmptyText
	}
	if k <= 0 {
		k = 10
	}

	vec, err := s.embedder.Embed(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("ragapp: embed hybrid query: %w", err)
	}

	if hs, ok := s.store.(vector.HybridSearcher); ok {
		matches, herr := hs.SearchHybrid(ctx, vector.HybridQuery{
			WorkspaceID:    ws,
			Namespace:      namespace,
			QueryText:      query,
			QueryVector:    vec,
			MetadataFilter: metaFilter,
			K:              k,
		})
		if herr != nil {
			return nil, fmt.Errorf("ragapp: hybrid search: %w", herr)
		}
		results := make([]domrag.Result, 0, len(matches))
		for _, m := range matches {
			results = append(results, domrag.Result{
				Chunk: unpack(vector.Match{ID: m.ID, Score: m.Score, Metadata: m.Metadata}),
				Score: m.Score,
			})
		}
		return results, nil
	}

	matches, serr := s.store.SearchInWorkspace(ctx, ws, namespace, vec, k)
	if serr != nil {
		return nil, fmt.Errorf("ragapp: hybrid fallback search: %w", serr)
	}
	results := make([]domrag.Result, 0, len(matches))
	for _, m := range matches {
		results = append(results, domrag.Result{Chunk: unpack(m), Score: m.Score})
	}
	return results, nil
}
