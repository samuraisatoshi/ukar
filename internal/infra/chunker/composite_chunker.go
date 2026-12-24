// Package chunker — composite_chunker.go
// CompositeChunker routes to EntityChunker (code) or WindowChunker (docs/config)
// based on file extension.
package chunker

import (
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/rag"
)

var _ rag.Chunker = (*CompositeChunker)(nil)

// CompositeChunker selects the appropriate chunking strategy by file extension.
//
//   - Source-code extensions (.go, .ts, .py, …) → EntityChunker
//   - Everything else (.md, .yaml, .json, …)     → WindowChunker
//
// Use ChunkFile when you have domainmap entities; use Chunk for the generic
// rag.Chunker interface (routes by "ext" metadata key, no entity enrichment).
type CompositeChunker struct {
	entity *EntityChunker
	window *WindowChunker
}

// NewCompositeChunker returns a CompositeChunker wiring the two delegates.
func NewCompositeChunker() *CompositeChunker {
	return &CompositeChunker{
		entity: NewEntityChunker(),
		window: NewWindowChunker(),
	}
}

// Chunk implements rag.Chunker. It dispatches on doc.Metadata["ext"].
// Source-code files go to the entity chunker's window fallback; all others
// go to WindowChunker. For entity-level chunking call ChunkFile instead.
func (c *CompositeChunker) Chunk(doc rag.Document) []rag.Chunk {
	ext := strings.ToLower(doc.Metadata["ext"])
	if IsCodeExt(ext) {
		return c.entity.Chunk(doc)
	}
	return c.window.Chunk(doc)
}

// ChunkFile reads absPath, selects the strategy by extension, and applies
// entity-level chunking for code files (when entities are non-empty) or
// window chunking for everything else.
//
// docID uniquely identifies this file in the vector store (e.g. a UUID or
// a deterministic hash of the workspace-relative path).
func (c *CompositeChunker) ChunkFile(
	docID, absPath string,
	entities []domainmap.CodeEntity,
) ([]rag.Chunk, error) {
	ext := strings.ToLower(ExtForPath(absPath))

	if IsCodeExt(ext) {
		return c.entity.ChunkWithEntities(docID, absPath, entities)
	}

	text, err := readFileText(absPath)
	if err != nil {
		return nil, fmt.Errorf("composite_chunker: %w", err)
	}
	if text == "" {
		return nil, nil
	}

	doc := rag.Document{
		ID:     docID,
		Source: absPath,
		Text:   text,
		Metadata: map[string]string{
			"ext":             ext,
			"file":            absPath,
			"bounded_context": InferBoundedContext(absPath),
		},
	}
	return c.window.Chunk(doc), nil
}
