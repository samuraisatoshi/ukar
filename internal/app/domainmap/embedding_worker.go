package dmapp

import (
	"context"
	"maps"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

const (
	defaultEmbedBatchSize = 256
	defaultEmbedInterval  = 5 * time.Second
)

// pendingEmbeddingStore is the narrow port the worker needs (DIP). Satisfied by
// *postgres.PgEntityRepo.
type pendingEmbeddingStore interface {
	ListPendingEmbedding(ctx context.Context, limit int) ([]domainmap.CodeEntity, error)
	SetEmbeddingID(ctx context.Context, workspaceID, fqn, embeddingID string) error
}

// EmbeddingWorker drains entities pending embedding (EmbeddingID empty) across ALL
// workspaces and embeds them in batch (EP-118 W2). It runs decoupled from any
// request (context.Background) and off the analyze critical path, so active
// sessions never wait on embedding. Load on the single-slot embed backend is low
// and steady: one batch (one EmbedBatch call) at a time; fairness across
// workspaces comes from the store ordering pending rows by workspace.
type EmbeddingWorker struct {
	store       pendingEmbeddingStore
	embedder    inference.Embedder
	vectorStore vector.VectorStore
	ctxProvider RichEntityContextProvider
	batchSize   int
	interval    time.Duration
}

// NewEmbeddingWorker constructs the worker with default batch size and interval.
func NewEmbeddingWorker(store pendingEmbeddingStore, emb inference.Embedder, vs vector.VectorStore) *EmbeddingWorker {
	return &EmbeddingWorker{
		store:       store,
		embedder:    emb,
		vectorStore: vs,
		batchSize:   defaultEmbedBatchSize,
		interval:    defaultEmbedInterval,
	}
}

// Run drains pending embeddings until ctx is cancelled. Each cycle processes at
// most one batch; a full/partial batch loops immediately (drain the backlog),
// while an empty result (or error) waits interval before re-checking.
func (w *EmbeddingWorker) Run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		n, err := w.drainOnce(ctx)
		if err == nil && n > 0 {
			continue // more may be pending — keep draining, one batch at a time
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(w.interval):
		}
	}
}

// drainOnce embeds one batch of pending entities and returns how many it embedded.
func (w *EmbeddingWorker) drainOnce(ctx context.Context) (int, error) {
	entities, err := w.store.ListPendingEmbedding(ctx, w.batchSize)
	if err != nil || len(entities) == 0 {
		return 0, err
	}

	enriched := w.enrichByWorkspace(ctx, entities)
	toEmbed := make([]domainmap.CodeEntity, 0, len(entities))
	docs := make([]domainmap.RichEntityDoc, 0, len(entities))
	texts := make([]string, 0, len(entities))
	for _, e := range entities {
		var rctx domainmap.RichEntityContext
		if m, ok := enriched[e.WorkspaceID]; ok {
			rctx = m[e.FQN]
		}
		doc := domainmap.BuildRichEntityDoc(e, rctx)
		if e.ContentHash != "" && e.ContentHash == doc.ContentHash && e.EmbeddingID != "" {
			continue
		}
		toEmbed = append(toEmbed, e)
		docs = append(docs, doc)
		texts = append(texts, doc.Content)
	}
	if len(toEmbed) == 0 {
		return 0, nil
	}

	vecs, err := w.embedder.EmbedBatch(ctx, texts)
	if err != nil {
		return 0, err
	}

	embs := make([]vector.Embedding, len(toEmbed))
	for i, e := range toEmbed {
		doc := docs[i]
		meta := map[string]string{
			"_text":        doc.Content,
			"fqn":          e.FQN,
			"kind":         string(e.Kind),
			"workspace":    e.WorkspaceID,
			"workspace_id": e.WorkspaceID,
			"content_hash": doc.ContentHash,
			"doc_rev":      doc.Revision,
		}
		if doc.Calls != "" {
			meta["calls"] = doc.Calls
		}
		if doc.CalledBy != "" {
			meta["called_by"] = doc.CalledBy
		}
		maps.Copy(meta, doc.Tags)
		embs[i] = vector.Embedding{
			ID:          embeddingID(e.WorkspaceID, e.FQN),
			WorkspaceID: e.WorkspaceID,
			Namespace:   domainmap.EntityVectorNamespace,
			Vector:      vecs[i],
			Metadata:    meta,
		}
	}
	if err := w.vectorStore.Upsert(ctx, embs...); err != nil {
		return 0, err
	}

	hashStore, hasHashStore := w.store.(embeddingHashStore)
	for i, e := range toEmbed {
		id := embeddingID(e.WorkspaceID, e.FQN)
		if hasHashStore {
			if err := hashStore.SetEmbeddingWithHash(ctx, e.WorkspaceID, e.FQN, id, docs[i].ContentHash); err != nil {
				return 0, err
			}
			continue
		}
		if err := w.store.SetEmbeddingID(ctx, e.WorkspaceID, e.FQN, id); err != nil {
			return 0, err
		}
	}
	return len(toEmbed), nil
}

func (w *EmbeddingWorker) enrichByWorkspace(ctx context.Context, entities []domainmap.CodeEntity) map[string]map[string]domainmap.RichEntityContext {
	if w.ctxProvider == nil {
		return nil
	}
	grouped := make(map[string][]domainmap.CodeEntity)
	for _, e := range entities {
		grouped[e.WorkspaceID] = append(grouped[e.WorkspaceID], e)
	}
	out := make(map[string]map[string]domainmap.RichEntityContext, len(grouped))
	for ws, batch := range grouped {
		if ws == "" {
			continue
		}
		if enriched, err := w.ctxProvider.EnrichEntities(ctx, ws, batch); err == nil {
			out[ws] = enriched
		}
	}
	return out
}
