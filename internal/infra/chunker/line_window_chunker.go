// Package chunker — line_window_chunker.go
// LineWindowChunker splits documents by lines rather than characters.
// Designed for source files and config files where line numbers carry meaning
// (file.query returns line_start/line_end for verification).
package chunker

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/rag"
)

const (
	DefaultLineWindowSize    = 50
	DefaultLineWindowOverlap = 10
)

// LineWindowChunker splits a Document into overlapping line-window chunks.
// Each chunk carries line_start and line_end metadata (1-based) so callers
// can surface exact file locations in file.query responses.
type LineWindowChunker struct {
	windowSize int
	overlap    int
}

// NewLineWindowChunker returns a LineWindowChunker with the given window and
// overlap. Pass 0 to use the defaults (50 / 10).
func NewLineWindowChunker(windowSize, overlap int) *LineWindowChunker {
	if windowSize <= 0 {
		windowSize = DefaultLineWindowSize
	}
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= windowSize {
		overlap = windowSize / 4
	}
	return &LineWindowChunker{windowSize: windowSize, overlap: overlap}
}

// Chunk splits doc into line-window chunks. Returns nil when Text is empty.
func (c *LineWindowChunker) Chunk(doc rag.Document) []rag.Chunk {
	if doc.Text == "" {
		return nil
	}

	lines := strings.Split(doc.Text, "\n")
	total := len(lines)
	step := max(1, c.windowSize-c.overlap)

	lang := doc.Metadata["language"]
	if lang == "" {
		lang = langFromSource(doc.Metadata["source"])
	}

	var chunks []rag.Chunk
	index := 0
	for start := 0; start < total; start += step {
		end := min(start+c.windowSize, total)
		text := strings.Join(lines[start:end], "\n")
		text = strings.TrimSpace(text)
		if text == "" {
			index++
			continue
		}

		meta := copyMetadata(doc.Metadata)
		meta["line_start"] = strconv.Itoa(start + 1) // 1-based
		meta["line_end"] = strconv.Itoa(end)
		meta["language"] = lang

		chunks = append(chunks, rag.Chunk{
			ID:       doc.ID + "#" + strconv.Itoa(index),
			DocID:    doc.ID,
			Index:    index,
			Text:     text,
			Metadata: meta,
		})
		index++
	}
	return chunks
}

// langFromSource derives a language hint from a source path or basename.
func langFromSource(source string) string {
	if source == "" {
		return "text"
	}
	base := filepath.Base(source)
	lower := strings.ToLower(base)
	// Basename-first for extensionless Makefile-family files.
	switch lower {
	case "makefile", "gnumakefile", "bsdmakefile":
		return "makefile"
	case "dockerfile":
		return "dockerfile"
	}
	ext := strings.ToLower(filepath.Ext(source))
	switch ext {
	case ".sh", ".bash":
		return "shell"
	case ".tf", ".tfvars":
		return "terraform"
	case ".yaml", ".yml":
		return "yaml"
	case ".json":
		return "json"
	case ".toml":
		return "toml"
	case ".mk":
		return "makefile"
	case ".go":
		return "go"
	case ".py":
		return "python"
	case ".ts", ".tsx":
		return "typescript"
	case ".js", ".jsx":
		return "javascript"
	}
	return "text"
}
