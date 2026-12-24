package rag_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// fakeChunker splits Document.Text on double-newlines ("\n\n"), producing one
// Chunk per paragraph. An empty Text yields nil. Chunk IDs follow the
// convention "<DocID>#<Index>". Metadata is copied (not aliased) from the
// parent Document.
type fakeChunker struct{}

// compile-time assertion: fakeChunker satisfies rag.Chunker.
var _ rag.Chunker = (*fakeChunker)(nil)

// Chunk implements rag.Chunker for fakeChunker.
func (f *fakeChunker) Chunk(doc rag.Document) []rag.Chunk {
	if doc.Text == "" {
		return nil
	}

	paragraphs := strings.Split(doc.Text, "\n\n")
	chunks := make([]rag.Chunk, 0, len(paragraphs))

	for i, para := range paragraphs {
		// Copy metadata to avoid aliasing between sibling chunks.
		meta := make(map[string]string, len(doc.Metadata))
		for k, v := range doc.Metadata {
			meta[k] = v
		}

		chunks = append(chunks, rag.Chunk{
			ID:       fmt.Sprintf("%s#%d", doc.ID, i),
			DocID:    doc.ID,
			Index:    i,
			Text:     para,
			Metadata: meta,
		})
	}

	return chunks
}

// TestChunkerContract verifies the core behavioural contract of a Chunker
// implementation:
//   - A Document with N paragraphs produces N Chunks.
//   - Chunk IDs follow the "<DocID>#<Index>" convention.
//   - Index values are sequential starting from 0.
//   - Metadata is propagated to every Chunk.
//   - An empty Document.Text produces zero Chunks (nil return is acceptable).
func TestChunkerContract(t *testing.T) {
	t.Parallel()

	const docID = "doc-abc"
	const docSource = "test://source"

	meta := map[string]string{
		"author":       "tester",
		"content-type": "text/plain",
	}

	doc := rag.Document{
		ID:     docID,
		Source: docSource,
		Text:   "Paragraph one.\n\nParagraph two.\n\nParagraph three.",
		Metadata: map[string]string{
			"author":       "tester",
			"content-type": "text/plain",
		},
	}

	chunker := &fakeChunker{}
	chunks := chunker.Chunk(doc)

	// --- 3 paragraphs → 3 chunks ---
	if got, want := len(chunks), 3; got != want {
		t.Fatalf("len(chunks) = %d, want %d", got, want)
	}

	// --- IDs, Index, and Metadata for each chunk ---
	for i, c := range chunks {
		wantID := fmt.Sprintf("%s#%d", docID, i)
		if c.ID != wantID {
			t.Errorf("chunks[%d].ID = %q, want %q", i, c.ID, wantID)
		}

		if c.DocID != docID {
			t.Errorf("chunks[%d].DocID = %q, want %q", i, c.DocID, docID)
		}

		if c.Index != i {
			t.Errorf("chunks[%d].Index = %d, want %d", i, c.Index, i)
		}

		for k, wantV := range meta {
			if gotV := c.Metadata[k]; gotV != wantV {
				t.Errorf("chunks[%d].Metadata[%q] = %q, want %q", i, k, gotV, wantV)
			}
		}
	}

	// --- Metadata must not alias the source map (mutation isolation) ---
	chunks[0].Metadata["author"] = "mutated"
	if doc.Metadata["author"] == "mutated" {
		t.Error("chunk Metadata aliases parent Document.Metadata; expected a copy")
	}

	// --- Empty Text → zero chunks ---
	emptyDoc := rag.Document{
		ID:   "doc-empty",
		Text: "",
	}
	emptyChunks := chunker.Chunk(emptyDoc)
	if len(emptyChunks) != 0 {
		t.Errorf("empty text: len(chunks) = %d, want 0", len(emptyChunks))
	}
}
