package ragapp

import (
	"context"
	"strconv"
	"testing"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// countingEmbedder wraps fakeEmbedder and records how many times EmbedBatch
// is invoked and the total number of texts embedded across all calls — used
// to prove IndexVault batches its embed calls (CD-VAULT-REINDEX-EOF-DIAGNOSE)
// instead of issuing one call per chunk, which pushed a full vault reindex's
// wall-clock time past the parent process's exec.CommandContext timeout.
type countingEmbedder struct {
	fakeEmbedder
	calls      int
	totalTexts int
}

func (c *countingEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	c.calls++
	c.totalTexts += len(texts)
	return c.fakeEmbedder.EmbedBatch(ctx, texts)
}

// manyParaChunker splits doc.Text into exactly N single-word paragraphs so
// a test can precisely control the chunk count independent of fakeChunker's
// blank-line splitting.
type fixedChunkCountChunker struct{ n int }

func (f fixedChunkCountChunker) Chunk(doc domrag.Document) []domrag.Chunk {
	chunks := make([]domrag.Chunk, f.n)
	for i := 0; i < f.n; i++ {
		chunks[i] = domrag.Chunk{ID: doc.ID + "#" + strconv.Itoa(i), DocID: doc.ID, Index: i, Text: "chunk text", Metadata: map[string]string{}}
	}
	return chunks
}

// TestIndexVault_BatchesEmbedCalls proves IndexVault embeds in sub-batches
// of ~128 chunks per backend call rather than one call per chunk. 300 chunks
// across 3 documents must take ceil(300/128)=3 EmbedBatch calls, never 300.
func TestIndexVault_BatchesEmbedCalls(t *testing.T) {
	store := newFakeStore()
	embedder := &countingEmbedder{}
	svc := NewService(fixedChunkCountChunker{n: 100}, embedder, store)

	docs := []domrag.Document{
		{ID: "d1", Text: "x"},
		{ID: "d2", Text: "x"},
		{ID: "d3", Text: "x"},
	}
	if err := svc.IndexVault(context.Background(), "WS", docs...); err != nil {
		t.Fatalf("IndexVault: %v", err)
	}

	const wantChunks = 300
	const batchSize = 128
	wantCalls := (wantChunks + batchSize - 1) / batchSize // ceil division = 3

	if embedder.totalTexts != wantChunks {
		t.Fatalf("totalTexts = %d, want %d", embedder.totalTexts, wantChunks)
	}
	if embedder.calls != wantCalls {
		t.Fatalf("EmbedBatch calls = %d, want %d (batched, not one call per chunk)", embedder.calls, wantCalls)
	}
}
