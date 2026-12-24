// Package chunker — window_chunker.go
// WindowChunker splits documents using adaptive window sizes keyed on file
// extension. Markdown documents are split on heading boundaries (H1/H2/H3)
// instead of a fixed character window.
package chunker

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/rag"
)

var _ rag.Chunker = (*WindowChunker)(nil)

// windowSpec describes the sliding-window parameters for a file type.
type windowSpec struct {
	size    int
	overlap int
}

// extSpecs maps lower-case file extensions to their window parameters.
// Extensions not listed fall through to defaultSpec.
var extSpecs = map[string]windowSpec{
	".yaml": {200, 30},
	".yml":  {200, 30},
	".toml": {200, 30},
	".json": {300, 40},
	".html": {400, 60},
	".htm":  {400, 60},
	".xml":  {350, 50},
}

var defaultSpec = windowSpec{350, 50}

// headingPrefixes are the Markdown heading markers we split on.
var headingPrefixes = []string{"# ", "## ", "### "}

// WindowChunker implements rag.Chunker with file-type–aware window sizes.
// For Markdown files it splits on H1/H2/H3 boundaries. For all other types it
// uses a sliding rune window whose size and overlap are selected from extSpecs.
type WindowChunker struct{}

// NewWindowChunker returns a ready-to-use WindowChunker.
func NewWindowChunker() *WindowChunker { return &WindowChunker{} }

// Chunk splits doc into an ordered sequence of Chunks. The splitting strategy
// is selected based on the "ext" key in doc.Metadata:
//   - ".md" / ".mdx"  → header-split (H1/H2/H3 boundaries)
//   - listed extension → per-extension window spec
//   - anything else   → defaultSpec window
func (w *WindowChunker) Chunk(doc rag.Document) []rag.Chunk {
	if doc.Text == "" {
		return nil
	}

	ext := strings.ToLower(doc.Metadata["ext"])
	if ext == ".md" || ext == ".mdx" {
		return headerSplit(doc)
	}

	spec, ok := extSpecs[ext]
	if !ok {
		spec = defaultSpec
	}
	return windowSplit(doc, spec.size, spec.overlap)
}

// headerSplit divides Markdown text at H1/H2/H3 headings. Each section
// carries the heading line at the top so the chunk is self-contained.
func headerSplit(doc rag.Document) []rag.Chunk {
	lines := strings.Split(doc.Text, "\n")

	var cuts []int
	for i, line := range lines {
		t := strings.TrimSpace(line)
		for _, pfx := range headingPrefixes {
			if strings.HasPrefix(t, pfx) {
				cuts = append(cuts, i)
				break
			}
		}
	}

	if len(cuts) == 0 {
		// No headings — treat as one chunk.
		return []rag.Chunk{{
			ID:       doc.ID + "#0",
			DocID:    doc.ID,
			Index:    0,
			Text:     doc.Text,
			Metadata: copyMetadata(doc.Metadata),
		}}
	}

	chunks := make([]rag.Chunk, 0, len(cuts))
	for i, start := range cuts {
		end := len(lines)
		if i+1 < len(cuts) {
			end = cuts[i+1]
		}
		text := strings.Join(lines[start:end], "\n")
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		chunks = append(chunks, rag.Chunk{
			ID:       doc.ID + "#" + strconv.Itoa(i),
			DocID:    doc.ID,
			Index:    i,
			Text:     text,
			Metadata: copyMetadata(doc.Metadata),
		})
	}
	return chunks
}

// windowSplit performs the classic sliding-rune-window split used by all
// non-Markdown types.
func windowSplit(doc rag.Document, size, overlap int) []rag.Chunk {
	if size <= 0 {
		size = defaultSpec.size
	}
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= size {
		overlap = size / 4
	}
	step := max(1, size-overlap)

	runes := []rune(doc.Text)
	total := len(runes)

	var chunks []rag.Chunk
	index := 0
	for start := 0; start < total; start += step {
		end := min(start+size, total)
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

// ExtForPath returns the lower-cased file extension for a given path, e.g.
// ".go", ".md". Used by callers building a Document from a filesystem path.
func ExtForPath(path string) string {
	return strings.ToLower(filepath.Ext(path))
}
