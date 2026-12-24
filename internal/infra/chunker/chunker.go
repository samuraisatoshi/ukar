// Package chunker provides concrete implementations of the rag.Chunker port.
// All implementations are stdlib-only and CGO_ENABLED=0 safe.
//
// Layering: chunker (infra) imports internal/domain/rag; it must NOT import
// internal/app or any external dependency.
package chunker

import (
	"strconv"

	"github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// defaultSize is the rune-count used when New receives size <= 0.
const defaultSize = 512

// FixedSizeChunker splits a Document into fixed-size, optionally overlapping
// windows measured in Unicode code points (runes). It satisfies rag.Chunker.
//
// Fields:
//   - Size    – maximum rune count per chunk (must be > 0; clamped by New).
//   - Overlap – how many runes from the tail of chunk i are repeated at the
//     head of chunk i+1 (must satisfy 0 ≤ Overlap < Size; clamped by New).
type FixedSizeChunker struct {
	// Size is the maximum number of runes per chunk.
	Size int

	// Overlap is the number of runes shared between consecutive chunks.
	Overlap int
}

// Compile-time assertion: FixedSizeChunker implements rag.Chunker.
var _ rag.Chunker = FixedSizeChunker{}

// New constructs a FixedSizeChunker with sane defaults and range clamping:
//   - size  <= 0       → 512
//   - overlap < 0      → 0
//   - overlap >= size  → size/4  (guarantees step = size-overlap >= 1)
func New(size, overlap int) FixedSizeChunker {
	if size <= 0 {
		size = defaultSize
	}
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= size {
		overlap = size / 4
	}
	return FixedSizeChunker{Size: size, Overlap: overlap}
}

// Chunk splits doc into an ordered sequence of Chunks using a sliding window
// of Size runes and a step of (Size - Overlap) runes.
//
// Contract:
//   - Returns nil when doc.Text is empty (never returns an error).
//   - Chunks are ordered by ascending Index (0-based).
//   - Each Chunk.Metadata is an independent copy of doc.Metadata; mutations
//     to one chunk do not propagate to siblings or to the original document.
//   - The last window may be shorter than Size when the remaining runes do not
//     fill a full window.
//   - Multibyte characters are never split: the algorithm operates on []rune,
//     so every chunk boundary aligns to a code-point boundary.
func (c FixedSizeChunker) Chunk(doc rag.Document) []rag.Chunk {
	if doc.Text == "" {
		return nil
	}

	runes := []rune(doc.Text)
	total := len(runes)

	size := c.Size
	if size <= 0 {
		size = defaultSize
	}

	overlap := c.Overlap
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= size {
		overlap = size / 4
	}

	step := size - overlap
	if step < 1 {
		step = 1
	}

	// Pre-calculate chunk count so we can allocate the slice once.
	count := 0
	for start := 0; start < total; start += step {
		count++
	}

	chunks := make([]rag.Chunk, 0, count)

	index := 0
	for start := 0; start < total; start += step {
		end := start + size
		if end > total {
			end = total
		}

		chunks = append(chunks, rag.Chunk{
			ID:       doc.ID + "#" + strconv.Itoa(index),
			DocID:    doc.ID,
			Index:    index,
			Text:     string(runes[start:end]),
			Metadata: copyMetadata(doc.Metadata),
		})

		index++
	}

	return chunks
}

// copyMetadata returns a shallow copy of m, or nil when m is nil.
// Each chunk must receive its own map so that a caller mutating one chunk's
// Metadata does not affect siblings or the source Document.
func copyMetadata(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	cp := make(map[string]string, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}
