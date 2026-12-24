package ragapp

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// ---------------------------------------------------------------------------
// fakeChunker — splits doc.Text on blank lines ("\n\n"); one chunk per paragraph.
// ---------------------------------------------------------------------------

type fakeChunker struct{}

func (fakeChunker) Chunk(doc domrag.Document) []domrag.Chunk {
	if doc.Text == "" {
		return nil
	}
	paras := strings.Split(doc.Text, "\n\n")
	chunks := make([]domrag.Chunk, 0, len(paras))
	for i, p := range paras {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		meta := make(map[string]string, len(doc.Metadata))
		for k, v := range doc.Metadata {
			meta[k] = v
		}
		chunks = append(chunks, domrag.Chunk{
			ID:       doc.ID + "#" + strconv.Itoa(i),
			DocID:    doc.ID,
			Index:    i,
			Text:     p,
			Metadata: meta,
		})
	}
	return chunks
}

// ---------------------------------------------------------------------------
// fakeEmbedder — deterministic 8-float vector derived from text rune sums.
// ---------------------------------------------------------------------------

type fakeEmbedder struct{}

func (fakeEmbedder) Dimensions() int { return 8 }

func (f fakeEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		v, err := f.Embed(ctx, t)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func (fakeEmbedder) Embed(_ context.Context, text string) ([]float32, error) {
	v := make([]float32, 8)
	for i, r := range text {
		v[i%8] += float32(r)
	}
	return v, nil
}

// ---------------------------------------------------------------------------
// fakeStore — in-memory map; Search returns up to k matches in insertion order,
// all with Score=1.0 (sufficient for unit testing).
// ---------------------------------------------------------------------------

type fakeStore struct {
	order []string
	data  map[string]vector.Embedding
}

func newFakeStore() *fakeStore {
	return &fakeStore{data: make(map[string]vector.Embedding)}
}

func (fs *fakeStore) Upsert(_ context.Context, items ...vector.Embedding) error {
	for _, item := range items {
		if _, exists := fs.data[item.ID]; !exists {
			fs.order = append(fs.order, item.ID)
		}
		fs.data[item.ID] = item
	}
	return nil
}

func (fs *fakeStore) Search(_ context.Context, _ string, _ []float32, k int) ([]vector.Match, error) {
	if k <= 0 {
		return nil, vector.ErrInvalidK
	}
	out := make([]vector.Match, 0, k)
	for _, id := range fs.order {
		if len(out) >= k {
			break
		}
		emb := fs.data[id]
		out = append(out, vector.Match{
			ID:       emb.ID,
			Score:    1.0,
			Metadata: emb.Metadata,
		})
	}
	return out, nil
}

func (fs *fakeStore) SearchInWorkspace(_ context.Context, _, _ string, _ []float32, _ int) ([]vector.Match, error) {
	return nil, nil
}

func (fs *fakeStore) SearchInNamespace(_ context.Context, namespace string, _ []float32, k int) ([]vector.Match, error) {
	if k <= 0 {
		return nil, vector.ErrInvalidK
	}
	out := make([]vector.Match, 0, k)
	for _, id := range fs.order {
		if len(out) >= k {
			break
		}
		emb := fs.data[id]
		if emb.Metadata["namespace"] != namespace {
			continue
		}
		out = append(out, vector.Match{
			ID:       emb.ID,
			Score:    1.0,
			Metadata: emb.Metadata,
		})
	}
	return out, nil
}

func (fs *fakeStore) LatestIndexedAt(_ context.Context, _, _, _ string) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

// TestIndex verifies that indexing one document with three paragraphs results
// in exactly three embeddings, each carrying the correct _text metadata key.
func TestIndex(t *testing.T) {
	store := newFakeStore()
	svc := NewService(fakeChunker{}, fakeEmbedder{}, store)

	doc := domrag.Document{
		ID:   "d",
		Text: "alpha\n\nbeta\n\ngamma",
	}
	if err := svc.Index(context.Background(), doc); err != nil {
		t.Fatalf("Index: %v", err)
	}

	if got := len(store.data); got != 3 {
		t.Fatalf("want 3 embeddings; got %d", got)
	}

	for i, para := range []string{"alpha", "beta", "gamma"} {
		id := "d#" + strconv.Itoa(i)
		emb, ok := store.data[id]
		if !ok {
			t.Fatalf("missing embedding %q", id)
		}
		if emb.Metadata[metaText] != para {
			t.Errorf("embedding %q: _text=%q; want %q", id, emb.Metadata[metaText], para)
		}
	}
}

// TestSearch verifies that Search returns the correct number of results with
// Chunk fields reconstructed from stored metadata and reserved keys stripped.
func TestSearch(t *testing.T) {
	store := newFakeStore()
	svc := NewService(fakeChunker{}, fakeEmbedder{}, store)

	doc := domrag.Document{
		ID:       "d",
		Text:     "alpha\n\nbeta\n\ngamma",
		Metadata: map[string]string{"author": "tester"},
	}
	if err := svc.Index(context.Background(), doc); err != nil {
		t.Fatalf("Index: %v", err)
	}

	results, err := svc.Search(context.Background(), "q", 2)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("want 2 results; got %d", len(results))
	}

	// First result must be the first chunk (alpha, index 0).
	r := results[0]
	if r.Chunk.DocID != "d" {
		t.Errorf("DocID=%q; want %q", r.Chunk.DocID, "d")
	}
	if r.Chunk.Index != 0 {
		t.Errorf("Index=%d; want 0", r.Chunk.Index)
	}
	if r.Chunk.Text != "alpha" {
		t.Errorf("Text=%q; want %q", r.Chunk.Text, "alpha")
	}
	if r.Score != 1.0 {
		t.Errorf("Score=%v; want 1.0", r.Score)
	}

	// Reserved keys must be absent from Chunk.Metadata.
	for _, key := range []string{metaText, metaDocID, metaIndex} {
		if _, found := r.Chunk.Metadata[key]; found {
			t.Errorf("reserved key %q must not appear in Chunk.Metadata", key)
		}
	}

	// User-defined metadata must survive.
	if r.Chunk.Metadata["author"] != "tester" {
		t.Errorf("user metadata author=%q; want %q", r.Chunk.Metadata["author"], "tester")
	}
}

// TestSearchEmptyQuery verifies that an empty query returns domrag.ErrEmptyText.
func TestSearchEmptyQuery(t *testing.T) {
	svc := NewService(fakeChunker{}, fakeEmbedder{}, newFakeStore())
	_, err := svc.Search(context.Background(), "", 3)
	if err != domrag.ErrEmptyText {
		t.Fatalf("want domrag.ErrEmptyText; got %v", err)
	}
}
