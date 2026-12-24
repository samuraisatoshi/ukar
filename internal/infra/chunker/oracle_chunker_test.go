package chunker_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
)

// ── fixtures ──────────────────────────────────────────────────────────────────

const oracleDoc = `# Tool Reference — RAG

## rag-oracle-search

Search the oracle index.

**Args:**
- query (string, required)
- top_k (number, optional)

` + "```" + `
rag-oracle-search query="how to create card"
` + "```" + `

## rag-snippet

Retrieve snippets with context.

**Args:**
- query (string, required)

## Necessidades cobertas (quando buscar isto)

Use quando precisar de guidance sobre tools.

## rag-status

Show RAG index status.
`

const docWithFrontmatter = `title: Card Lifecycle Guide
domain: governance
tags: [kanban, card]
related_tools: [kanban.card-move, kanban.card-get]
search_phrases:
  - como mover um card de backlog para grooming
  - lifecycle do card no kanban

## card-lifecycle

Card lifecycle defines the set of statuses a card traverses from backlog to done.

## card-lifecycle-parameters

The card_id parameter is a string identifying the target card.
`

const docWithAllSectionTypes = `title: Test Tool Guide
domain: tools
tags: [test]
related_tools: []
search_phrases:
  - how to use test tool
  - test tool example

## test-tool

Overview of the test tool.

## test-tool-parameters

Parameters for the test tool.

## test-tool-example

Example usage of the test tool.

## test-tool-errors

Common errors with the test tool.

## test-tool-antipatterns

What not to do with the test tool.
`

// ── existing behaviour (backward compat) ────────────────────────────────────

func TestOracleChunker_FiltersMetaSections(t *testing.T) {
	c := chunker.NewOracleChunker()
	chunks := c.Chunk(rag.Document{ID: "rag-ref", Text: oracleDoc})

	if len(chunks) != 3 {
		t.Errorf("expected 3 chunks, got %d", len(chunks))
		for i, ch := range chunks {
			t.Logf("chunk[%d] tool_name=%s", i, ch.Metadata["tool_name"])
		}
	}

	toolNames := make(map[string]bool)
	for _, ch := range chunks {
		toolNames[ch.Metadata["tool_name"]] = true
		if ch.Metadata["tool_name"] == "" {
			t.Errorf("chunk missing tool_name metadata: %s", ch.Text[:min(50, len(ch.Text))])
		}
	}

	for _, expected := range []string{"rag-oracle-search", "rag-snippet", "rag-status"} {
		if !toolNames[expected] {
			t.Errorf("expected tool_name %q not found in chunks", expected)
		}
	}
	if toolNames["Necessidades cobertas (quando buscar isto)"] {
		t.Error("meta-section should have been filtered out")
	}
}

func TestOracleChunker_EmptyDoc(t *testing.T) {
	c := chunker.NewOracleChunker()
	chunks := c.Chunk(rag.Document{ID: "empty", Text: ""})
	if chunks != nil {
		t.Errorf("expected nil for empty doc, got %d chunks", len(chunks))
	}
}

func TestOracleChunker_NoToolSections(t *testing.T) {
	c := chunker.NewOracleChunker()
	doc := rag.Document{ID: "meta-only", Text: "# Doc\n\n## Overview\n\nSome prose.\n\n## Quando usar\n\nMore prose.\n"}
	chunks := c.Chunk(doc)
	if len(chunks) != 0 {
		t.Errorf("expected 0 chunks for doc with only meta-sections, got %d", len(chunks))
	}
}

// ── new: frontmatter extraction ───────────────────────────────────────────────

func TestOracleChunker_ExtractFrontmatter(t *testing.T) {
	c := chunker.NewOracleChunker()
	chunks := c.Chunk(rag.Document{ID: "card-lifecycle", Source: "card-lifecycle.md", Text: docWithFrontmatter})

	if len(chunks) != 2 {
		t.Fatalf("expected 2 chunks, got %d", len(chunks))
	}

	for _, ch := range chunks {
		if ch.Metadata["domain"] != "governance" {
			t.Errorf("expected domain=governance, got %q", ch.Metadata["domain"])
		}
		if ch.Metadata["title"] != "Card Lifecycle Guide" {
			t.Errorf("expected title='Card Lifecycle Guide', got %q", ch.Metadata["title"])
		}
		if ch.Metadata["tags"] == "" {
			t.Error("expected tags metadata to be set")
		}
		if ch.Metadata["related_tools"] == "" {
			t.Error("expected related_tools metadata to be set")
		}
		if ch.Metadata["source_guide"] != "card-lifecycle" {
			t.Errorf("expected source_guide=card-lifecycle, got %q", ch.Metadata["source_guide"])
		}
	}
}

func TestOracleChunker_FrontmatterGracefulFallback(t *testing.T) {
	c := chunker.NewOracleChunker()
	// Document without frontmatter — must still produce chunks.
	chunks := c.Chunk(rag.Document{ID: "rag-ref", Text: oracleDoc})
	if len(chunks) == 0 {
		t.Fatal("expected chunks for doc without frontmatter")
	}
	// chunk_type must default to "overview".
	for _, ch := range chunks {
		if ch.Metadata["chunk_type"] != "overview" {
			t.Errorf("expected chunk_type=overview for no-frontmatter doc, got %q", ch.Metadata["chunk_type"])
		}
	}
}

// ── new: chunk_type derivation ────────────────────────────────────────────────

func TestOracleChunker_DeriveChunkType(t *testing.T) {
	c := chunker.NewOracleChunker()
	chunks := c.Chunk(rag.Document{ID: "test", Source: "test.md", Text: docWithAllSectionTypes})

	if len(chunks) != 5 {
		t.Fatalf("expected 5 chunks, got %d", len(chunks))
	}

	wantTypes := []string{"overview", "parameters", "example", "errors", "antipatterns"}
	for i, want := range wantTypes {
		if got := chunks[i].Metadata["chunk_type"]; got != want {
			t.Errorf("chunk[%d] chunk_type=%q, want %q", i, got, want)
		}
	}

	for _, ch := range chunks {
		if ch.Metadata["tool_name"] != "test-tool" {
			t.Errorf("expected tool_name=test-tool, got %q", ch.Metadata["tool_name"])
		}
	}
}

// ── new: search_phrases augmentation ─────────────────────────────────────────

func TestOracleChunker_SearchPhrasesAugmentation(t *testing.T) {
	c := chunker.NewOracleChunker()
	chunks := c.Chunk(rag.Document{ID: "card-lifecycle", Source: "card-lifecycle.md", Text: docWithFrontmatter})

	if len(chunks) < 2 {
		t.Fatalf("expected at least 2 chunks, got %d", len(chunks))
	}

	var overview, params rag.Chunk
	for _, ch := range chunks {
		switch ch.Metadata["chunk_type"] {
		case "overview":
			overview = ch
		case "parameters":
			params = ch
		}
	}

	if !strings.Contains(overview.Text, "como mover um card de backlog para grooming") {
		t.Error("overview chunk Text must contain search_phrases for embedding quality")
	}
	if strings.Contains(params.Text, "como mover um card de backlog para grooming") {
		t.Error("parameters chunk Text must not contain search_phrases")
	}

	// search_phrases also stored in metadata on all chunks.
	if overview.Metadata["search_phrases"] == "" {
		t.Error("overview chunk must carry search_phrases in metadata")
	}
	if params.Metadata["search_phrases"] == "" {
		t.Error("all chunks must carry search_phrases in metadata for reference")
	}
}

// ── new: fence-safety (CT-ORACONF-1) ──────────────────────────────────────────

const docFenceContainsHeading = `title: Test Fence Guide
domain: tools
tags: [test]
related_tools: []
search_phrases:
  - test fence guide
  - fence heading safety

## test-fence

Overview text before the fence.

` + "```" + `
Status atual:
## Progresso
- item 1
- item 2
` + "```" + `

More overview text after the fence, still the same section.

## test-fence-parameters

Parameters section.
`

func TestOracleChunker_HeadingInsideFenceIsNotSectionBreak(t *testing.T) {
	c := chunker.NewOracleChunker()
	chunks := c.Chunk(rag.Document{ID: "test-fence", Source: "test-fence.md", Text: docFenceContainsHeading})

	if len(chunks) != 2 {
		t.Fatalf("expected 2 chunks (fence must not split the section), got %d", len(chunks))
	}

	var overview rag.Chunk
	for _, ch := range chunks {
		if ch.Metadata["chunk_type"] == "overview" {
			overview = ch
		}
	}
	if !strings.Contains(overview.Text, "## Progresso") {
		t.Error("a heading-looking line inside a ``` fence must remain as content of the enclosing section")
	}
	if !strings.Contains(overview.Text, "More overview text after the fence") {
		t.Error("content after the fence must not be truncated")
	}
}

const docTildeFenceContainsHeading = `title: Test Tilde Fence
domain: tools
tags: [test]
related_tools: []
search_phrases:
  - tilde fence heading safety
  - test tool tilde

## tilde-fence-tool

Overview before.

~~~
## Not A Heading
~~~

Overview after.
`

func TestOracleChunker_HeadingInsideTildeFenceIsNotSectionBreak(t *testing.T) {
	c := chunker.NewOracleChunker()
	chunks := c.Chunk(rag.Document{ID: "tilde", Source: "tilde.md", Text: docTildeFenceContainsHeading})

	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk, got %d", len(chunks))
	}
	if !strings.Contains(chunks[0].Text, "## Not A Heading") {
		t.Error("a heading-looking line inside a ~~~ fence must remain as content")
	}
	if !strings.Contains(chunks[0].Text, "Overview after.") {
		t.Error("content after the ~~~ fence must not be truncated")
	}
}

const docMismatchedFenceMarkers = `title: Mismatched Fence
domain: tools
tags: [test]
related_tools: []
search_phrases:
  - mismatched fence markers
  - fence marker safety

## mismatched-fence-tool

Before.

~~~
` + "```" + `
## Still Inside
~~~

After.
`

func TestOracleChunker_MismatchedFenceMarkersDoNotCrossClose(t *testing.T) {
	c := chunker.NewOracleChunker()
	chunks := c.Chunk(rag.Document{ID: "mismatched", Source: "mismatched.md", Text: docMismatchedFenceMarkers})

	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk, got %d", len(chunks))
	}
	text := chunks[0].Text
	if !strings.Contains(text, "## Still Inside") || !strings.Contains(text, "After.") {
		t.Error("a ``` line inside an open ~~~ fence must not close it — content through the real ~~~ close must be preserved")
	}
}

const docUnterminatedFence = `title: Unterminated Fence
domain: tools
tags: [test]
related_tools: []
search_phrases:
  - unterminated fence guide
  - dangling code fence

## unterminated-fence-tool

Before the fence.

` + "```" + `
## Looks like heading but is fence content
Still fence content, never closed.

## another-tool

This never becomes its own section because the fence above never closed.
`

func TestOracleChunker_UnterminatedFenceDegradesSafely(t *testing.T) {
	c := chunker.NewOracleChunker()
	chunks := c.Chunk(rag.Document{ID: "unterminated", Source: "unterminated.md", Text: docUnterminatedFence})

	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk (unterminated fence swallows the rest of the doc), got %d", len(chunks))
	}
	text := chunks[0].Text
	if !strings.Contains(text, "## another-tool") {
		t.Error("everything after an unterminated fence must degrade to plain content of the current section")
	}
	if !strings.Contains(text, "This never becomes its own section") {
		t.Error("trailing content after an unterminated fence must be preserved, not dropped")
	}
}

// ── new: regression against the real oracle-guides corpus ────────────────────

// legacyToolHeadingRE mirrors oracle_chunker.go's unexported toolHeadingRE so the
// pre-fence-fix section-boundary rule can be reproduced here without depending on
// any of the package's (now fence-aware) internals.
var legacyToolHeadingRE = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)*$`)

// legacySectionCount reproduces the pre-CT-ORACONF-1 section splitting: every
// line starting with "## " ended the previous section and, if its slug matched
// the tool-heading pattern, opened a new one — with no fence awareness at all.
// Frontmatter lines never start with "## ", so running this over the full
// document text (instead of the frontmatter-stripped body) yields the same
// section boundaries the old Chunk() produced.
func legacySectionCount(text string) int {
	lines := strings.Split(text, "\n")
	count := 0
	var cur []string
	inSection := false
	flush := func() {
		if inSection && strings.TrimSpace(strings.Join(cur, "\n")) != "" {
			count++
		}
		cur = nil
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "## ") {
			flush()
			slug := strings.TrimPrefix(line, "## ")
			if legacyToolHeadingRE.MatchString(slug) {
				inSection = true
				cur = append(cur, line)
			} else {
				inSection = false
			}
			continue
		}
		if inSection {
			cur = append(cur, line)
		}
	}
	flush()
	return count
}

// TestOracleChunker_RegressionRealGuidesUnchanged walks every real guide under
// docs/oracle-guides/ and asserts the fence-aware chunker produces the exact
// same section count the fence-blind legacy algorithm would have produced.
// None of the current guides have a heading-looking line inside a fence, so
// this must hold exactly — any mismatch means the fence-safety fix altered
// chunking for a real, already-indexed guide.
func TestOracleChunker_RegressionRealGuidesUnchanged(t *testing.T) {
	guidesDir := filepath.Join("..", "..", "..", "docs", "oracle-guides")
	entries, err := os.ReadDir(guidesDir)
	if err != nil {
		t.Fatalf("cannot read guides dir %s: %v", guidesDir, err)
	}

	c := chunker.NewOracleChunker()
	checked := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(guidesDir, e.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		text := string(data)

		want := legacySectionCount(text)
		got := len(c.Chunk(rag.Document{ID: e.Name(), Source: e.Name(), Text: text}))
		if got != want {
			t.Errorf("%s: fence-aware chunker changed section count: legacy=%d fence-aware=%d", e.Name(), want, got)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no guide files found under docs/oracle-guides — regression check did not run")
	}
	t.Logf("regression: %d real oracle guides produced identical chunk counts before/after the fence-safety fix", checked)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
