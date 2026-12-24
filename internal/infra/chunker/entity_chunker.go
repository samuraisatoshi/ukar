// Package chunker — entity_chunker.go
// EntityChunker produces one rag.Chunk per CodeEntity using the entity's start
// line and the next entity's start line as the boundary. This is optimal for
// codebases with ≤530 LOC files: character-window chunking would capture the
// entire file in a single chunk, making semantic search meaningless.
package chunker

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// codeExts is the set of source-code file extensions routed to EntityChunker.
var codeExts = map[string]bool{
	".go": true, ".ts": true, ".tsx": true, ".js": true,
	".mjs": true, ".cjs": true, ".jsx": true, ".py": true,
	".kt": true, ".kts": true, ".rs": true, ".swift": true,
	".dart": true, ".cs": true,
}

// IsCodeExt reports whether ext (e.g. ".go") is a source-code extension.
func IsCodeExt(ext string) bool { return codeExts[strings.ToLower(ext)] }

// EntityChunker produces chunks aligned to domainmap entity boundaries.
// When no entities are available for a file it falls back to WindowChunker
// with a small default window suitable for code (200 chars, 0 overlap).
type EntityChunker struct {
	fallback *WindowChunker
}

// NewEntityChunker returns a ready-to-use EntityChunker.
func NewEntityChunker() *EntityChunker {
	return &EntityChunker{fallback: NewWindowChunker()}
}

// Chunk implements rag.Chunker using a small-window fallback. Prefer
// ChunkWithEntities when domainmap results are available.
func (e *EntityChunker) Chunk(doc rag.Document) []rag.Chunk {
	return e.fallback.Chunk(doc)
}

var _ rag.Chunker = (*EntityChunker)(nil)

// fileEntity pairs an entity with the absolute path of its source file.
type fileEntity struct {
	fqn  string
	kind string
	line int // 1-based
}

// ChunkWithEntities produces one chunk per entity in the file at absPath.
// Entities not belonging to absPath are filtered out. The caller must provide
// the full set of entities for the workspace; this method selects and sorts
// the subset for this file.
//
// line_end is inferred as (next_entity.Line - 1), or EOF for the last entity.
// BoundedContext is inferred from absPath via InferBoundedContext.
func (e *EntityChunker) ChunkWithEntities(
	docID, absPath string,
	entities []domainmap.CodeEntity,
) ([]rag.Chunk, error) {
	// Filter entities belonging to this file (match by base or abs path).
	var local []fileEntity
	for _, en := range entities {
		if matchesFile(en.File, absPath) {
			local = append(local, fileEntity{
				fqn:  en.FQN,
				kind: string(en.Kind),
				line: en.Line,
			})
		}
	}

	if len(local) == 0 {
		// Fallback: read file and use window chunker.
		text, err := readFileText(absPath)
		if err != nil {
			return nil, err
		}
		ext := strings.ToLower(filepath.Ext(absPath))
		meta := map[string]string{"ext": ext, "file": absPath}
		return e.fallback.Chunk(rag.Document{ID: docID, Source: absPath, Text: text, Metadata: meta}), nil
	}

	sort.Slice(local, func(i, j int) bool { return local[i].line < local[j].line })

	lines, err := readLines(absPath)
	if err != nil {
		return nil, err
	}

	bc := InferBoundedContext(absPath)
	ext := strings.ToLower(filepath.Ext(absPath))

	chunks := make([]rag.Chunk, 0, len(local))
	for i, ent := range local {
		startIdx := max(0, ent.line-1) // convert to 0-based

		endIdx := len(lines)
		if i+1 < len(local) {
			next := local[i+1].line - 1
			if next > startIdx {
				endIdx = next
			}
		}
		if endIdx > len(lines) {
			endIdx = len(lines)
		}

		text := strings.Join(lines[startIdx:endIdx], "\n")
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}

		chunks = append(chunks, rag.Chunk{
			ID:             fmt.Sprintf("%s#%d", docID, i),
			DocID:          docID,
			Index:          i,
			Text:           text,
			EntityFQN:      ent.fqn,
			Kind:           ent.kind,
			BoundedContext: bc,
			Metadata: map[string]string{
				"ext":  ext,
				"file": absPath,
				"line": fmt.Sprintf("%d", ent.line),
			},
		})
	}
	return chunks, nil
}

// matchesFile returns true when entityFile matches absPath by suffix or equality.
func matchesFile(entityFile, absPath string) bool {
	if entityFile == "" {
		return false
	}
	entityFile = filepath.ToSlash(entityFile)
	absPath = filepath.ToSlash(absPath)
	return entityFile == absPath || strings.HasSuffix(absPath, "/"+entityFile)
}

// readLines reads all lines of a file into a slice (no trailing newline per element).
func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("entity_chunker: open %s: %w", path, err)
	}
	defer f.Close()

	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	return lines, sc.Err()
}

// readFileText reads an entire file as a string.
func readFileText(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("entity_chunker: read %s: %w", path, err)
	}
	return string(b), nil
}
