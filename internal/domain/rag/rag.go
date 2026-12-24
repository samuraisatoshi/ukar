// Package rag defines the core domain entities and ports for Retrieval-Augmented
// Generation (RAG). It is stdlib-only and must not import internal/infra or
// internal/app — domain objects know nothing about persistence or transport.
//
// Layering: Chunker (domain port) ← infra adapters (later cards).
// The RAG use-case/service that wires Chunker + Embedder + VectorStore is
// defined in a subsequent card; this package provides only the value types and
// the Chunker abstraction.
package rag

import "errors"

// ErrEmptyText is returned (or checked) whenever a Document with an empty Text
// field is passed to an operation that requires content.
var ErrEmptyText = errors.New("rag: empty document text")

// Document is the raw input unit for the RAG pipeline. A document maps to a
// single source artefact (file, web page, database row, etc.) before it is
// split into searchable Chunks.
type Document struct {
	// ID uniquely identifies the document within the corpus. Typically a UUID or
	// a deterministic hash of Source. Required; must be non-empty.
	ID string

	// Source is a human-readable locator for the origin of the document content
	// (e.g. a file path, URL, or database primary key). Optional but recommended
	// for provenance tracking.
	Source string

	// Text is the raw textual content of the document. Chunker implementations
	// must treat an empty Text as a no-op (returning nil / empty slice) rather
	// than an error, so callers can safely pipe documents in batch without
	// pre-filtering.
	Text string

	// Metadata carries arbitrary key-value pairs (e.g. author, created_at,
	// content-type) that are propagated to every Chunk derived from this
	// Document, enabling downstream filtering at search time.
	Metadata map[string]string
}

// Chunk is a contiguous sub-section of a Document produced by a Chunker. Each
// Chunk is the unit that gets embedded and stored in the VectorStore.
type Chunk struct {
	// ID uniquely identifies this chunk. Convention: "<DocID>#<Index>" (e.g.
	// "doc-42#0"), but implementations may use any stable, unique scheme.
	ID string `json:"id"`

	// DocID is the ID of the parent Document. Enables joining a search result
	// back to its source document.
	DocID string `json:"doc_id"`

	// Index is the zero-based position of this chunk within the parent Document.
	// Useful for reconstructing reading order and for context-window expansion
	// strategies (fetch chunk N-1 and N+1 around a hit).
	Index int `json:"index"`

	// Text is the textual content of this chunk. It is a substring (or derived
	// form) of Document.Text.
	Text string `json:"text"`

	// Metadata is propagated verbatim from the parent Document.Metadata. Chunker
	// implementations should copy — not alias — the map so mutations by one chunk
	// do not affect siblings.
	Metadata map[string]string `json:"metadata,omitempty"`

	// Topological enrichment — populated by domainmap_analyze integration.
	// All fields are optional; zero-value means not yet enriched.
	EntityFQN      string   `json:"entity_fqn,omitempty"`      // fully-qualified entity name (e.g. "rag.Chunk")
	Kind           string   `json:"kind,omitempty"`            // entity kind: struct|interface|func|method
	BoundedContext string   `json:"bounded_context,omitempty"` // bounded context name (e.g. "rag", "agentops")
	Calls          []string `json:"calls,omitempty"`           // FQNs this entity directly calls
	CalledBy       []string `json:"called_by,omitempty"`       // FQNs that call this entity
}

// Result is a single hit returned by a similarity search over the vector index.
// It pairs the matched Chunk with the relevance Score assigned by the index.
type Result struct {
	// Chunk is the matched chunk, including its full text and metadata.
	Chunk Chunk `json:"chunk"`

	// Score is the similarity score as reported by the VectorStore (e.g. cosine
	// similarity in the range [0, 1] for normalised vectors; higher = more
	// relevant). The exact range depends on the VectorStore implementation.
	Score float32 `json:"score"`
}

// Chunker is the domain port for splitting a Document into a sequence of Chunks
// suitable for embedding. Implementations (e.g. fixed-size, sentence-aware,
// recursive character) live in internal/infra or internal/app and are wired at
// the composition root.
//
// Contract:
//   - If doc.Text is empty, Chunk must return nil (or an empty slice) — never
//     an error — so callers can safely batch-process heterogeneous corpora.
//   - The returned slice is ordered by ascending Index.
//   - Each Chunk.Metadata must be a distinct copy of doc.Metadata (no aliasing).
type Chunker interface {
	// Chunk splits doc into an ordered slice of Chunks. Returns nil when
	// doc.Text is empty.
	Chunk(doc Document) []Chunk
}
