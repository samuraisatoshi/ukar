package dmapp

import (
	"context"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// --- local fakes (internal test package; cannot see dmapp_test fakes) ---

type wkEmbedder struct{}

func (wkEmbedder) Dimensions() int { return 3 }
func (wkEmbedder) Embed(_ context.Context, _ string) ([]float32, error) {
	return []float32{1, 2, 3}, nil
}
func (wkEmbedder) EmbedBatch(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = []float32{1, 2, 3}
	}
	return out, nil
}

type wkVectorStore struct{ upserts []vector.Embedding }

func (s *wkVectorStore) Upsert(_ context.Context, items ...vector.Embedding) error {
	s.upserts = append(s.upserts, items...)
	return nil
}
func (s *wkVectorStore) Search(context.Context, string, []float32, int) ([]vector.Match, error) {
	return nil, nil
}
func (s *wkVectorStore) SearchInWorkspace(context.Context, string, string, []float32, int) ([]vector.Match, error) {
	return nil, nil
}
func (s *wkVectorStore) LatestIndexedAt(context.Context, string, string, string) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

type fakePendingStore struct {
	pending []domainmap.CodeEntity
	marked  map[string]string // "ws|fqn" -> embeddingID
}

func (f *fakePendingStore) ListPendingEmbedding(_ context.Context, limit int) ([]domainmap.CodeEntity, error) {
	if len(f.pending) == 0 {
		return nil, nil
	}
	if limit > 0 && limit < len(f.pending) {
		out := f.pending[:limit]
		f.pending = f.pending[limit:]
		return out, nil
	}
	out := f.pending
	f.pending = nil
	return out, nil
}

func (f *fakePendingStore) SetEmbeddingID(_ context.Context, workspaceID, fqn, embeddingID string) error {
	if f.marked == nil {
		f.marked = map[string]string{}
	}
	f.marked[workspaceID+"|"+fqn] = embeddingID
	return nil
}

func TestEmbeddingWorker_DrainOnce_BatchesAndMarks(t *testing.T) {
	store := &fakePendingStore{pending: []domainmap.CodeEntity{
		{WorkspaceID: "WS-A", FQN: "pkg.Foo", Kind: domainmap.EntityKindFunc},
		{WorkspaceID: "WS-A", FQN: "pkg.Bar", Kind: domainmap.EntityKindStruct},
		{WorkspaceID: "WS-B", FQN: "pkg.Baz", Kind: domainmap.EntityKindFunc},
	}}
	vs := &wkVectorStore{}
	w := NewEmbeddingWorker(store, wkEmbedder{}, vs)

	n, err := w.drainOnce(context.Background())
	if err != nil {
		t.Fatalf("drainOnce: %v", err)
	}
	if n != 3 {
		t.Fatalf("want 3 embedded, got %d", n)
	}
	if len(vs.upserts) != 3 {
		t.Fatalf("want 3 vector upserts, got %d", len(vs.upserts))
	}
	if len(store.marked) != 3 {
		t.Fatalf("want 3 entities marked, got %d", len(store.marked))
	}
	for _, e := range vs.upserts {
		if e.Namespace != "code" || e.Metadata["workspace"] == "" || e.Metadata["fqn"] == "" {
			t.Errorf("embedding %q: bad namespace/metadata %+v", e.ID, e.Metadata)
		}
	}
	if got := store.marked["WS-A|pkg.Foo"]; got != embeddingID("WS-A", "pkg.Foo") {
		t.Errorf("marked embeddingID=%q, want %q", got, embeddingID("WS-A", "pkg.Foo"))
	}
}

func TestEmbeddingWorker_DrainOnce_EmptyIsNoop(t *testing.T) {
	vs := &wkVectorStore{}
	w := NewEmbeddingWorker(&fakePendingStore{}, wkEmbedder{}, vs)
	n, err := w.drainOnce(context.Background())
	if err != nil || n != 0 {
		t.Fatalf("empty drain: n=%d err=%v", n, err)
	}
	if len(vs.upserts) != 0 {
		t.Fatalf("no upserts expected; got %d", len(vs.upserts))
	}
}
