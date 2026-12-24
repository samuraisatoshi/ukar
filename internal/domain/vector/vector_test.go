package vector_test

import (
	"context"
	"math"
	"sort"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// fakeStore is an in-memory VectorStore (cosine similarity) for contract tests.
type fakeStore struct{ items map[string]vector.Embedding }

var _ vector.VectorStore = (*fakeStore)(nil)

func newFake() *fakeStore { return &fakeStore{items: map[string]vector.Embedding{}} }

func (f *fakeStore) Upsert(_ context.Context, items ...vector.Embedding) error {
	for _, it := range items {
		f.items[it.ID] = it
	}
	return nil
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

func (f *fakeStore) SearchInNamespace(_ context.Context, namespace string, query []float32, k int) ([]vector.Match, error) {
	if len(query) == 0 {
		return nil, vector.ErrEmptyQuery
	}
	if k <= 0 {
		return nil, vector.ErrInvalidK
	}
	out := make([]vector.Match, 0, len(f.items))
	for _, it := range f.items {
		if it.Metadata["namespace"] != namespace {
			continue
		}
		out = append(out, vector.Match{ID: it.ID, Score: cosine(query, it.Vector), Metadata: it.Metadata})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > k {
		out = out[:k]
	}
	return out, nil
}

func (f *fakeStore) SearchInWorkspace(_ context.Context, workspaceID, namespace string, query []float32, k int) ([]vector.Match, error) {
	if len(query) == 0 {
		return nil, vector.ErrEmptyQuery
	}
	if k <= 0 {
		return nil, vector.ErrInvalidK
	}
	out := make([]vector.Match, 0, len(f.items))
	for _, it := range f.items {
		if it.WorkspaceID != workspaceID || it.Namespace != namespace {
			continue
		}
		out = append(out, vector.Match{ID: it.ID, Score: cosine(query, it.Vector), Metadata: it.Metadata})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > k {
		out = out[:k]
	}
	return out, nil
}

func (f *fakeStore) LatestIndexedAt(_ context.Context, _, _, _ string) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

func (f *fakeStore) Search(_ context.Context, _ string, query []float32, k int) ([]vector.Match, error) {
	if len(query) == 0 {
		return nil, vector.ErrEmptyQuery
	}
	if k <= 0 {
		return nil, vector.ErrInvalidK
	}
	out := make([]vector.Match, 0, len(f.items))
	for _, it := range f.items {
		out = append(out, vector.Match{ID: it.ID, Score: cosine(query, it.Vector), Metadata: it.Metadata})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > k {
		out = out[:k]
	}
	return out, nil
}

func TestVectorStoreContract(t *testing.T) {
	ctx := context.Background()
	s := newFake()

	if err := s.Upsert(ctx,
		vector.Embedding{ID: "a", Vector: []float32{1, 0, 0}},
		vector.Embedding{ID: "b", Vector: []float32{0, 1, 0}},
		vector.Embedding{ID: "c", Vector: []float32{0.9, 0.1, 0}},
	); err != nil {
		t.Fatalf("Upsert: %v", err)
	}

	got, err := s.Search(ctx, "", []float32{1, 0, 0}, 2)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].ID != "a" {
		t.Fatalf("top match = %s, want a", got[0].ID)
	}
	if got[0].Score < got[1].Score {
		t.Fatalf("results not sorted by descending score: %+v", got)
	}

	if _, err := s.Search(ctx, "", nil, 3); err != vector.ErrEmptyQuery {
		t.Fatalf("empty query error = %v, want ErrEmptyQuery", err)
	}
	if _, err := s.Search(ctx, "", []float32{1}, 0); err != vector.ErrInvalidK {
		t.Fatalf("invalid k error = %v, want ErrInvalidK", err)
	}
}
