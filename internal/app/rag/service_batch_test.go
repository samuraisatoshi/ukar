package ragapp

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// withFastRetryBackoff temporarily shrinks embedRetryBackoff to microseconds so
// retry tests don't wait on the real (multi-second) backoff schedule.
func withFastRetryBackoff(t *testing.T) {
	t.Helper()
	orig := embedRetryBackoff
	embedRetryBackoff = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	t.Cleanup(func() { embedRetryBackoff = orig })
}

// countingStore wraps fakeStore, recording the number of Upsert calls so tests
// can assert checkpointing granularity (one Upsert per sub-batch).
type countingStore struct {
	*fakeStore
	upsertCalls int
}

func newCountingStore() *countingStore {
	return &countingStore{fakeStore: newFakeStore()}
}

func (s *countingStore) Upsert(ctx context.Context, items ...vector.Embedding) error {
	s.upsertCalls++
	return s.fakeStore.Upsert(ctx, items...)
}

// flakyEmbedder fails the first failTimes calls to EmbedBatch, then delegates
// to fakeEmbedder. Used to exercise embedBatchWithRetry's recovery path.
type flakyEmbedder struct {
	fakeEmbedder
	failTimes int
	calls     int
}

func (f *flakyEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	f.calls++
	if f.calls <= f.failTimes {
		return nil, errors.New("ollama: context deadline exceeded")
	}
	return f.fakeEmbedder.EmbedBatch(ctx, texts)
}

// alwaysFailEmbedder fails every EmbedBatch call.
type alwaysFailEmbedder struct{ fakeEmbedder }

func (alwaysFailEmbedder) EmbedBatch(context.Context, []string) ([][]float32, error) {
	return nil, errors.New("ollama: context deadline exceeded")
}

// manyDocs returns n single-chunk documents (blank-line-free text, so
// fakeChunker produces exactly one chunk per document).
func manyDocs(n int) []domrag.Document {
	docs := make([]domrag.Document, n)
	for i := range docs {
		docs[i] = domrag.Document{ID: fmt.Sprintf("doc-%d", i), Text: fmt.Sprintf("text %d", i)}
	}
	return docs
}

// TestIndexBatch_SubBatchesAndUpsertsEach verifies IndexBatch splits into
// indexBatchSize groups and upserts each group as it's embedded, rather than
// accumulating everything into a single upsert at the end.
func TestIndexBatch_SubBatchesAndUpsertsEach(t *testing.T) {
	store := newCountingStore()
	svc := NewService(fakeChunker{}, fakeEmbedder{}, store)

	docs := manyDocs(2*indexBatchSize + 10)
	if err := svc.IndexBatch(context.Background(), docs...); err != nil {
		t.Fatalf("IndexBatch: %v", err)
	}
	if store.upsertCalls != 3 {
		t.Fatalf("expected 3 Upsert calls (128/128/10), got %d", store.upsertCalls)
	}
	if len(store.data) != len(docs) {
		t.Fatalf("expected %d embeddings stored, got %d", len(docs), len(store.data))
	}
}

// TestIndexBatch_RetryRecoversFromTransientFailure verifies a transient
// EmbedBatch error (e.g. Ollama timeout under load) is retried and does not
// fail the whole call.
func TestIndexBatch_RetryRecoversFromTransientFailure(t *testing.T) {
	withFastRetryBackoff(t)
	store := newFakeStore()
	embedder := &flakyEmbedder{failTimes: 2}
	svc := NewService(fakeChunker{}, embedder, store)

	docs := manyDocs(5)
	if err := svc.IndexBatch(context.Background(), docs...); err != nil {
		t.Fatalf("IndexBatch: expected recovery after retries, got error: %v", err)
	}
	if len(store.data) != 5 {
		t.Fatalf("expected 5 embeddings stored, got %d", len(store.data))
	}
	if embedder.calls != 3 {
		t.Fatalf("expected 3 EmbedBatch attempts (2 failures + 1 success), got %d", embedder.calls)
	}
}

// TestIndexBatch_PartialProgressSurvivesLaterFailure verifies that when a
// later sub-batch exhausts its retries and fails permanently, earlier
// sub-batches remain durably upserted (CD-RAG-INDEX-BATCH-TIMEOUT-FIX
// checkpoint guarantee) instead of the whole call discarding all progress.
func TestIndexBatch_PartialProgressSurvivesLaterFailure(t *testing.T) {
	withFastRetryBackoff(t)
	store := newFakeStore()
	// First sub-batch (128 docs) succeeds; embedder fails permanently starting
	// on the second EmbedBatch call, which covers the second sub-batch.
	embedder := &permanentFailAfter{failFromCall: 2, fakeEmbedder: fakeEmbedder{}}
	svc := NewService(fakeChunker{}, embedder, store)

	docs := manyDocs(indexBatchSize + 10)
	err := svc.IndexBatch(context.Background(), docs...)
	if err == nil {
		t.Fatal("expected error from the permanently failing second sub-batch")
	}
	if len(store.data) != indexBatchSize {
		t.Fatalf("expected first sub-batch (%d docs) already persisted, got %d", indexBatchSize, len(store.data))
	}
}

// permanentFailAfter succeeds on EmbedBatch calls before failFromCall, then
// fails on every call from failFromCall onward (simulating a persistent
// backend outage rather than a one-off transient blip).
type permanentFailAfter struct {
	fakeEmbedder
	failFromCall int
	calls        int
}

func (f *permanentFailAfter) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	f.calls++
	if f.calls >= f.failFromCall {
		return nil, errors.New("ollama: context deadline exceeded")
	}
	return f.fakeEmbedder.EmbedBatch(ctx, texts)
}

// TestIndexBatch_RetryExhaustedReturnsError verifies that a persistent
// failure still surfaces as an error after retries are exhausted, instead of
// retrying forever.
func TestIndexBatch_RetryExhaustedReturnsError(t *testing.T) {
	withFastRetryBackoff(t)
	store := newFakeStore()
	svc := NewService(fakeChunker{}, alwaysFailEmbedder{}, store)

	err := svc.IndexBatch(context.Background(), manyDocs(1)...)
	if err == nil {
		t.Fatal("expected error after retries exhausted")
	}
	if len(store.data) != 0 {
		t.Fatalf("expected nothing persisted on total failure, got %d", len(store.data))
	}
}
