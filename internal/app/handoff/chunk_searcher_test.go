package handoffapp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// fakeChunker splits text on "|" so tests control chunk count/content exactly,
// independent of the real fixed-size chunker's window math.
type fakeChunker struct{}

func (fakeChunker) Chunk(doc domrag.Document) []domrag.Chunk {
	if doc.Text == "" {
		return nil
	}
	parts := []string{}
	start := 0
	for i, r := range doc.Text {
		if r == '|' {
			parts = append(parts, doc.Text[start:i])
			start = i + 1
		}
	}
	parts = append(parts, doc.Text[start:])
	chunks := make([]domrag.Chunk, len(parts))
	for i, p := range parts {
		chunks[i] = domrag.Chunk{ID: doc.ID + "#" + string(rune('0'+i)), DocID: doc.ID, Index: i, Text: p}
	}
	return chunks
}

// fakeEmbedder returns a fixed 2D vector per text, looked up from a map — 2D
// (not 1D) is required because cosine similarity between same-signed scalars
// is always exactly 1, which would make ranking meaningless.
type fakeEmbedder struct {
	vectors map[string][2]float32
}

func (f fakeEmbedder) Embed(_ context.Context, text string) ([]float32, error) {
	if text == "" {
		return nil, inference.ErrEmptyInput
	}
	v := f.vectors[text]
	return []float32{v[0], v[1]}, nil
}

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

func (f fakeEmbedder) Dimensions() int { return 1 }

func TestTopK_RanksBySimilarityAndCapsAtK(t *testing.T) {
	// question points along the X axis; "about oranges" is closest in angle
	// (cosine ~0.98), "about bananas" is roughly diagonal (cosine ~0.71),
	// "about apples" points mostly along Y (cosine ~0.14) — a clear ranking.
	embedder := fakeEmbedder{vectors: map[string][2]float32{
		"about apples":  {0.1, 1.0},
		"about oranges": {1.0, 0.1},
		"about bananas": {0.7, 0.7},
		"question":      {1.0, 0.0},
	}}
	searcher := NewEphemeralChunkSearcher(embedder, fakeChunker{})

	chunks, total, err := searcher.TopK(context.Background(), "doc1", "about apples|about oranges|about bananas", "question", 2)
	if err != nil {
		t.Fatalf("TopK: %v", err)
	}
	if total != 3 {
		t.Fatalf("want total=3, got %d", total)
	}
	if len(chunks) != 2 {
		t.Fatalf("want 2 chunks (capped at k), got %d", len(chunks))
	}
	if chunks[0].Text != "about oranges" {
		t.Errorf("want top result %q (highest score), got %q", "about oranges", chunks[0].Text)
	}
}

func TestTopK_EmptyTextReturnsNoChunks(t *testing.T) {
	searcher := NewEphemeralChunkSearcher(fakeEmbedder{}, fakeChunker{})
	chunks, total, err := searcher.TopK(context.Background(), "doc1", "", "question", 5)
	if err != nil {
		t.Fatalf("TopK: %v", err)
	}
	if chunks != nil || total != 0 {
		t.Errorf("want no chunks for empty text, got chunks=%v total=%d", chunks, total)
	}
}
