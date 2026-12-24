package dmapp

import (
	"context"
	"fmt"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

const (
	defaultDeltaDebounce = 250 * time.Millisecond
	defaultDeltaMaxWait  = 2 * time.Second
	defaultDeltaPoll     = 200 * time.Millisecond
)

// DeltaReindexer processes a coalesced DeltaBatch without triggering the full
// one-hour reindex cooldown.
type DeltaReindexer interface {
	ReindexDelta(ctx context.Context, batch DeltaBatch) (int, error)
}

// ReindexDelta reindexes only entities matching batch.Files or batch.Symbols
// plus any ontology nodes listed in batch.OntologyIDs. It intentionally bypasses
// the one-hour full-reindex cooldown.
func (s *RAGIndexService) ReindexDelta(ctx context.Context, batch DeltaBatch) (int, error) {
	if batch.WorkspaceID == "" {
		return 0, nil
	}
	indexed := 0

	if len(batch.Files) > 0 || len(batch.Symbols) > 0 {
		fileSet := toSet(batch.Files)
		symSet := toSet(batch.Symbols)

		entities, err := s.reader.List(ctx, batch.WorkspaceID)
		if err != nil {
			return 0, fmt.Errorf("domainmap delta-index: list entities: %w", err)
		}
		matched := make([]domainmap.CodeEntity, 0, len(batch.Symbols)+len(batch.Files))
		for _, e := range entities {
			if _, ok := symSet[e.FQN]; ok {
				matched = append(matched, e)
				continue
			}
			if _, ok := fileSet[e.File]; ok {
				matched = append(matched, e)
			}
		}
		if len(matched) > 0 {
			calls, calledBy, rerr := s.buildCallMaps(ctx, batch.WorkspaceID)
			if rerr != nil {
				return 0, fmt.Errorf("domainmap delta-index: list relations: %w", rerr)
			}
			docs, _ := s.buildIndexDocs(ctx, batch.WorkspaceID, matched, calls, calledBy)
			for start := 0; start < len(docs); start += ragIndexBatchSize {
				end := min(start+ragIndexBatchSize, len(docs))
				if err := s.ragPort.IndexDocsBatch(ctx, docs[start:end]); err != nil {
					return indexed, fmt.Errorf("domainmap delta-index: batch [%d:%d]: %w", start, end, err)
				}
			}
			indexed += len(docs)
		}
	}

	if len(batch.OntologyIDs) > 0 && s.ontoIndexer != nil {
		n, oerr := s.ontoIndexer.IndexNodes(ctx, batch.WorkspaceID, batch.OntologyIDs)
		if oerr != nil {
			return indexed, fmt.Errorf("domainmap delta-index: ontology nodes: %w", oerr)
		}
		indexed += n
	}

	return indexed, nil
}

func toSet(items []string) map[string]struct{} {
	if len(items) == 0 {
		return nil
	}
	out := make(map[string]struct{}, len(items))
	for _, s := range items {
		out[s] = struct{}{}
	}
	return out
}

// DeltaRAGWorker consumes coalesced batches from DeltaIndexQueue and invokes
// DeltaReindexer promptly without waiting for a full-reindex cooldown.
type DeltaRAGWorker struct {
	queue     *DeltaIndexQueue
	reindexer DeltaReindexer
	debounce  time.Duration
	maxWait   time.Duration
	poll      time.Duration
	now       func() time.Time
}

// DeltaWorkerOption customizes DeltaRAGWorker timing.
type DeltaWorkerOption func(*DeltaRAGWorker)

// WithDeltaTimings overrides debounce, maxWait, and poll intervals.
func WithDeltaTimings(debounce, maxWait, poll time.Duration) DeltaWorkerOption {
	return func(w *DeltaRAGWorker) {
		if debounce >= 0 {
			w.debounce = debounce
		}
		if maxWait > 0 {
			w.maxWait = maxWait
		}
		if poll > 0 {
			w.poll = poll
		}
	}
}

// NewDeltaRAGWorker builds a DeltaRAGWorker with sensible event-driven defaults.
func NewDeltaRAGWorker(queue *DeltaIndexQueue, reindexer DeltaReindexer, opts ...DeltaWorkerOption) *DeltaRAGWorker {
	w := &DeltaRAGWorker{
		queue:     queue,
		reindexer: reindexer,
		debounce:  defaultDeltaDebounce,
		maxWait:   defaultDeltaMaxWait,
		poll:      defaultDeltaPoll,
		now:       func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		opt(w)
	}
	return w
}

// Run processes queued delta batches until ctx is cancelled.
func (w *DeltaRAGWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.poll)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if processed, _ := w.StepOnce(ctx); processed {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-w.queue.Notify():
		case <-ticker.C:
		}
	}
}

// StepOnce claims and processes at most one ready batch. Returns true if a batch was claimed.
func (w *DeltaRAGWorker) StepOnce(ctx context.Context) (bool, error) {
	batch, ok := w.queue.ClaimNext(w.now(), w.debounce, w.maxWait)
	if !ok {
		return false, nil
	}
	_, err := w.reindexer.ReindexDelta(ctx, batch)
	w.queue.Ack(batch.WorkspaceID, batch.Epoch, w.now(), err)
	return true, err
}
