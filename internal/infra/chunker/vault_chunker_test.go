package chunker_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
)

// fakeSingleChunker returns doc.Text as a single chunk, copying doc.Metadata
// verbatim — used to isolate VaultChunker's own classification behaviour from
// any inner-chunker splitting logic.
type fakeSingleChunker struct{}

func (fakeSingleChunker) Chunk(doc rag.Document) []rag.Chunk {
	if doc.Text == "" {
		return nil
	}
	meta := make(map[string]string, len(doc.Metadata))
	for k, v := range doc.Metadata {
		meta[k] = v
	}
	return []rag.Chunk{{ID: doc.ID + "#0", DocID: doc.ID, Index: 0, Text: doc.Text, Metadata: meta}}
}

func TestVaultChunker_DocClassByPath(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{"scope-doc current", "12-Scope-Docs/CD-FOO-scope.md", "scope-doc"},
		{"scope-doc legacy 11", "11-Scope-Docs/CD-FOO-scope.md", "scope-doc"},
		{"scope-doc plain folder", "scope-docs/CD-FOO-scope.md", "scope-doc"},
		{"scope-doc cards", "cards/CD-FOO.md", "scope-doc"},
		{"scope-doc 15-cards", "15-Cards/CD-FOO.md", "scope-doc"},
		{"scope-doc 02-cards", "02-Cards/CD-FOO.md", "scope-doc"},
		{"kb upper", "KB/some-entry.md", "kb"},
		{"kb lower", "kb/some-entry.md", "kb"},
		{"architecture plain", "architecture/overview.md", "architecture"},
		{"architecture numbered", "01-Architecture/overview.md", "architecture"},
		{"deploy plain", "deploy/runbook.md", "deploy"},
		{"deploy numbered", "14-Deploy/runbook.md", "deploy"},
		{"formal-spec plain", "formal-specs/spec.md", "formal-spec"},
		{"formal-spec numbered", "13-Formal-Specs/spec.md", "formal-spec"},
		{"reference tool-reference", "tool-reference/foo.md", "reference"},
		{"reference plain", "reference/foo.md", "reference"},
		{"reference domain", "11-Domain-Reference/foo.md", "reference"},
		{"fallback unknown folder", "09-Dashboards/whatever.md", "note"},
		{"fallback vault root file", "README.md", "note"},
		{"fallback empty source", "", "note"},
		{"case-insensitive mixed", "Cards/CD-BAR.md", "scope-doc"},
		{"absolute path with vault anchor", "/Users/x/repo/obsidian-vault/KB/entry.md", "kb"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vc := chunker.NewVaultChunker(fakeSingleChunker{})
			doc := rag.Document{ID: "doc", Source: tt.source, Text: "body text"}
			chunks := vc.Chunk(doc)
			if len(chunks) != 1 {
				t.Fatalf("expected 1 chunk, got %d", len(chunks))
			}
			if got := chunks[0].Metadata["doc_class"]; got != tt.want {
				t.Errorf("doc_class = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestVaultChunker_DocClass_FallsBackToMetadataSource(t *testing.T) {
	vc := chunker.NewVaultChunker(fakeSingleChunker{})
	doc := rag.Document{
		ID:       "doc",
		Text:     "body text",
		Metadata: map[string]string{"source": "KB/entry.md"},
	}
	chunks := vc.Chunk(doc)
	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk, got %d", len(chunks))
	}
	if got := chunks[0].Metadata["doc_class"]; got != "kb" {
		t.Errorf("doc_class = %q, want %q", got, "kb")
	}
}

func TestVaultChunker_FrontmatterCardAndEpicID(t *testing.T) {
	text := "---\n" +
		"card: CD-VAULT-CHUNKER-DOCCLASS\n" +
		"created: \"2026-08-15\"\n" +
		"epic: EP-VAULT-KANBAN-SSOT\n" +
		"status: doing\n" +
		"---\n" +
		"# Scope\n\nBody content here.\n"

	vc := chunker.NewVaultChunker(fakeSingleChunker{})
	doc := rag.Document{ID: "doc", Source: "12-Scope-Docs/CD-VAULT-CHUNKER-DOCCLASS-scope.md", Text: text}
	chunks := vc.Chunk(doc)
	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk, got %d", len(chunks))
	}
	meta := chunks[0].Metadata
	if meta["card_id"] != "CD-VAULT-CHUNKER-DOCCLASS" {
		t.Errorf("card_id = %q, want %q", meta["card_id"], "CD-VAULT-CHUNKER-DOCCLASS")
	}
	if meta["epic_id"] != "EP-VAULT-KANBAN-SSOT" {
		t.Errorf("epic_id = %q, want %q", meta["epic_id"], "EP-VAULT-KANBAN-SSOT")
	}
	if meta["doc_class"] != "scope-doc" {
		t.Errorf("doc_class = %q, want %q", meta["doc_class"], "scope-doc")
	}
	// Frontmatter block must not leak into the chunked body text.
	if got := chunks[0].Text; got == text || containsFrontmatterDelimiter(got) {
		t.Errorf("frontmatter block leaked into chunk text: %q", got)
	}
}

func containsFrontmatterDelimiter(s string) bool {
	for _, line := range splitLines(s) {
		if line == "---" {
			return true
		}
	}
	return false
}

func splitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	lines = append(lines, s[start:])
	return lines
}

func TestVaultChunker_NoFrontmatter_FallsBackToDocMetadataCardEpic(t *testing.T) {
	vc := chunker.NewVaultChunker(fakeSingleChunker{})
	doc := rag.Document{
		ID:     "doc",
		Source: "12-Scope-Docs/CD-FOO-scope.md",
		Text:   "no frontmatter here, just body",
		Metadata: map[string]string{
			"card_id": "CD-FOO",
			"epic_id": "EP-BAR",
		},
	}
	chunks := vc.Chunk(doc)
	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk, got %d", len(chunks))
	}
	meta := chunks[0].Metadata
	if meta["card_id"] != "CD-FOO" {
		t.Errorf("card_id = %q, want %q (fallback to doc.Metadata)", meta["card_id"], "CD-FOO")
	}
	if meta["epic_id"] != "EP-BAR" {
		t.Errorf("epic_id = %q, want %q (fallback to doc.Metadata)", meta["epic_id"], "EP-BAR")
	}
}

func TestVaultChunker_NoCardOrEpic_MetadataKeysOmitted(t *testing.T) {
	vc := chunker.NewVaultChunker(fakeSingleChunker{})
	doc := rag.Document{ID: "doc", Source: "KB/entry.md", Text: "plain body"}
	chunks := vc.Chunk(doc)
	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk, got %d", len(chunks))
	}
	meta := chunks[0].Metadata
	if _, ok := meta["card_id"]; ok {
		t.Errorf("card_id should be absent, got %q", meta["card_id"])
	}
	if _, ok := meta["epic_id"]; ok {
		t.Errorf("epic_id should be absent, got %q", meta["epic_id"])
	}
	if meta["doc_class"] != "kb" {
		t.Errorf("doc_class = %q, want %q", meta["doc_class"], "kb")
	}
}

func TestVaultChunker_EmptyText_ReturnsNil(t *testing.T) {
	vc := chunker.NewVaultChunker(fakeSingleChunker{})
	chunks := vc.Chunk(rag.Document{ID: "doc", Source: "KB/entry.md", Text: ""})
	if chunks != nil {
		t.Errorf("expected nil chunks for empty text, got %v", chunks)
	}
}

func TestVaultChunker_DoesNotMutateSharedMetadataMap(t *testing.T) {
	shared := map[string]string{"custom": "value"}
	vc := chunker.NewVaultChunker(fakeSingleChunker{})
	doc := rag.Document{ID: "doc", Source: "KB/entry.md", Text: "body", Metadata: shared}

	_ = vc.Chunk(doc)

	if len(shared) != 1 {
		t.Errorf("caller's metadata map was mutated: %v", shared)
	}
	if _, ok := shared["doc_class"]; ok {
		t.Errorf("doc_class leaked into caller's original metadata map")
	}
}

func TestVaultChunker_NilInner_DefaultsToWindowChunker_HeaderSplitsMarkdown(t *testing.T) {
	vc := chunker.NewVaultChunker(nil)
	text := "# Title\n\nIntro.\n\n## Section One\n\nContent one.\n\n## Section Two\n\nContent two.\n"
	doc := rag.Document{ID: "doc", Source: "KB/entry.md", Text: text}

	chunks := vc.Chunk(doc)
	if len(chunks) < 2 {
		t.Fatalf("expected header-split into >=2 chunks, got %d", len(chunks))
	}
	for _, ch := range chunks {
		if ch.Metadata["doc_class"] != "kb" {
			t.Errorf("chunk %s: doc_class = %q, want %q", ch.ID, ch.Metadata["doc_class"], "kb")
		}
	}
}

func TestVaultChunker_PreservesExistingMetadata(t *testing.T) {
	vc := chunker.NewVaultChunker(fakeSingleChunker{})
	doc := rag.Document{
		ID:     "doc",
		Source: "KB/entry.md",
		Text:   "body",
		Metadata: map[string]string{
			"namespace": "vault",
			"title":     "Entry Title",
		},
	}
	chunks := vc.Chunk(doc)
	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk, got %d", len(chunks))
	}
	meta := chunks[0].Metadata
	if meta["namespace"] != "vault" || meta["title"] != "Entry Title" {
		t.Errorf("pre-existing metadata not preserved: %v", meta)
	}
	if meta["doc_class"] != "kb" {
		t.Errorf("doc_class = %q, want %q", meta["doc_class"], "kb")
	}
}
