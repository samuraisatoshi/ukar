// Package chunker — oracle_chunker.go
// OracleChunker splits oracle guide documents into typed chunks using the
// vector-search-first schema: frontmatter extraction, chunk_type derivation
// from slug suffix, and search_phrases augmentation on overview embeddings.
//
// Schema: each guide starts with raw frontmatter (no --- delimiters) followed
// by H2 sections. Slugs carry a type suffix: -parameters, -example, -errors,
// -antipatterns. Sections without a suffix become "overview" chunks.
// search_phrases from the frontmatter are prepended to the overview chunk text
// to improve semantic retrieval without polluting typed-section embeddings.
package chunker

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/rag"
)

var (
	toolHeadingRE = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)*$`)
	// chunkTypeSuffixes in longest-first order so "-antipatterns" matches before "-parameters".
	chunkTypeSuffixes = []string{"-antipatterns", "-parameters", "-example", "-errors"}
)

// OracleChunker splits oracle guide markdown into typed chunks per the
// vector-search-first schema. Guides without frontmatter are processed with
// graceful fallback: chunk_type=overview, empty metadata fields.
type OracleChunker struct{}

// NewOracleChunker returns a ready-to-use OracleChunker.
func NewOracleChunker() *OracleChunker { return &OracleChunker{} }

// oracleFrontmatter holds parsed oracle guide metadata from the raw key-value
// block before the first heading.
type oracleFrontmatter struct {
	title        string
	domain       string
	tags         string // JSON-encoded array, e.g. ["kanban","card"]
	relatedTools string // JSON-encoded array
	phrases      string // newline-joined search phrases for embedding augmentation
}

// Chunk splits doc into typed oracle chunks. Returns nil when Text is empty.
// Each chunk carries chunk_type and source_guide metadata; overview chunks
// include search_phrases prepended to Text for embedding quality.
func (c *OracleChunker) Chunk(doc rag.Document) []rag.Chunk {
	if doc.Text == "" {
		return nil
	}
	lines := strings.Split(doc.Text, "\n")
	fm, bodyLines := extractOracleFrontmatter(lines)
	baseMeta := buildOracleMeta(doc.Metadata, doc.Source, fm)

	type section struct {
		slug  string
		lines []string
	}
	var sections []section
	var cur *section
	fence := ""

	for _, line := range bodyLines {
		if isDelim := fenceToggle(&fence, line); isDelim || fence != "" {
			if cur != nil {
				cur.lines = append(cur.lines, line)
			}
			continue
		}
		if strings.HasPrefix(line, "## ") {
			slug := strings.TrimPrefix(line, "## ")
			if isToolHeading(slug) {
				sections = append(sections, section{slug: slug})
				cur = &sections[len(sections)-1]
				cur.lines = append(cur.lines, line)
			} else {
				cur = nil
			}
			continue
		}
		if cur != nil {
			cur.lines = append(cur.lines, line)
		}
	}

	var chunks []rag.Chunk
	for i, s := range sections {
		text := strings.TrimSpace(strings.Join(s.lines, "\n"))
		if text == "" {
			continue
		}
		toolName, chunkType := deriveOracleChunkType(s.slug)
		meta := copyMetadata(baseMeta)
		meta["tool_name"] = toolName
		meta["chunk_type"] = chunkType

		embedText := text
		if chunkType == "overview" && fm.phrases != "" {
			embedText = fm.phrases + "\n\n" + text
		}

		chunks = append(chunks, rag.Chunk{
			ID:       doc.ID + "#" + strconv.Itoa(i),
			DocID:    doc.ID,
			Index:    i,
			Text:     embedText,
			Metadata: meta,
		})
	}
	return chunks
}

// extractOracleFrontmatter parses the raw key-value frontmatter block at the
// start of a guide. Frontmatter ends at the first heading or blank line (unless
// inside a search_phrases list). Guides starting with a heading return empty
// frontmatter and the full line slice as body.
func extractOracleFrontmatter(lines []string) (oracleFrontmatter, []string) {
	var fm oracleFrontmatter
	i := 0

	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	if i >= len(lines) {
		return fm, nil
	}
	if strings.HasPrefix(lines[i], "#") {
		return fm, lines[i:]
	}

	inPhrases := false
	var phrases []string

	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(line, "#") {
			break
		}
		if trimmed == "" {
			if !inPhrases {
				i++
				break
			}
			i++
			continue
		}

		if inPhrases && (strings.HasPrefix(line, "  - ") || strings.HasPrefix(trimmed, "- ")) {
			phrase := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
			phrase = strings.TrimSpace(strings.TrimPrefix(phrase, "-"))
			if phrase != "" {
				phrases = append(phrases, phrase)
			}
			i++
			continue
		}

		if idx := strings.Index(trimmed, ":"); idx > 0 {
			key := strings.TrimSpace(trimmed[:idx])
			val := strings.TrimSpace(trimmed[idx+1:])
			inPhrases = false
			switch key {
			case "title":
				fm.title = val
			case "domain":
				fm.domain = val
			case "tags":
				fm.tags = parseYAMLInlineArray(val)
			case "related_tools":
				fm.relatedTools = parseYAMLInlineArray(val)
			case "search_phrases":
				inPhrases = true
				_ = val
			}
		}
		i++
	}

	if len(phrases) > 0 {
		fm.phrases = strings.Join(phrases, "\n")
	}
	return fm, lines[i:]
}

// parseYAMLInlineArray converts "[val1, val2]" into a JSON array string.
// Returns the input unchanged when it is not a bracketed list.
func parseYAMLInlineArray(s string) string {
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return s
	}
	inner := s[1 : len(s)-1]
	parts := strings.Split(inner, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t != "" {
			out = append(out, `"`+t+`"`)
		}
	}
	return "[" + strings.Join(out, ",") + "]"
}

// buildOracleMeta constructs the shared metadata applied to every chunk,
// merging doc-level metadata with frontmatter fields.
func buildOracleMeta(docMeta map[string]string, source string, fm oracleFrontmatter) map[string]string {
	meta := copyMetadata(docMeta)
	if meta == nil {
		meta = make(map[string]string)
	}
	if source != "" {
		guide := strings.TrimSuffix(source, ".md")
		if idx := strings.LastIndex(guide, "/"); idx >= 0 {
			guide = guide[idx+1:]
		}
		meta["source_guide"] = guide
	}
	if fm.title != "" {
		meta["title"] = fm.title
	}
	if fm.domain != "" {
		meta["domain"] = fm.domain
	}
	if fm.tags != "" {
		meta["tags"] = fm.tags
	}
	if fm.relatedTools != "" {
		meta["related_tools"] = fm.relatedTools
	}
	if fm.phrases != "" {
		meta["search_phrases"] = fm.phrases
	}
	return meta
}

// deriveOracleChunkType extracts (toolName, chunkType) from a section slug.
// "card-lifecycle-parameters" → ("card-lifecycle", "parameters")
// "card-lifecycle"            → ("card-lifecycle", "overview")
func deriveOracleChunkType(slug string) (toolName, chunkType string) {
	for _, suffix := range chunkTypeSuffixes {
		if strings.HasSuffix(slug, suffix) {
			return strings.TrimSuffix(slug, suffix), strings.TrimPrefix(suffix, "-")
		}
	}
	return slug, "overview"
}

// isToolHeading returns true when heading matches the tool-name pattern.
func isToolHeading(heading string) bool {
	return toolHeadingRE.MatchString(heading)
}

// fenceToggle updates *fence on a line that starts with a code fence marker
// (``` or ~~~) and reports whether this line is itself a delimiter. Inside an
// open fence only the marker that opened it can close it — matching
// CommonMark, backtick and tilde fences don't close each other. An
// unterminated fence never resets, so every remaining line is treated as
// content of the section that was current when the fence opened.
func fenceToggle(fence *string, line string) bool {
	if *fence == "" {
		if strings.HasPrefix(line, "```") {
			*fence = "```"
			return true
		}
		if strings.HasPrefix(line, "~~~") {
			*fence = "~~~"
			return true
		}
		return false
	}
	if strings.HasPrefix(line, *fence) {
		*fence = ""
		return true
	}
	return false
}
