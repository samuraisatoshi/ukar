package main

import (
	"strings"
	"testing"
)

// ── inferDomain ──────────────────────────────────────────────────────────────

func TestInferDomain_EpicIDTakesPriority(t *testing.T) {
	front := map[string]string{"epic_id": "EP-079", "card_id": "CD-999"}
	if got := inferDomain("cards/x.md", front); got != "rag" {
		t.Errorf("epic EP-079: got %q, want \"rag\"", got)
	}
}

func TestInferDomain_CardIDExact(t *testing.T) {
	front := map[string]string{"card_id": "CD-838"}
	if got := inferDomain("12-Scope-Docs/CD-838.md", front); got != "rag" {
		t.Errorf("card CD-838: got %q, want \"rag\"", got)
	}
}

func TestInferDomain_CardIDSecurityRange(t *testing.T) {
	front := map[string]string{"card_id": "CD-832"}
	if got := inferDomain("12-Scope-Docs/CD-832.md", front); got != "security" {
		t.Errorf("card CD-832: got %q, want \"security\"", got)
	}
}

func TestInferDomain_DirFallback(t *testing.T) {
	front := map[string]string{}
	if got := inferDomain("tool-reference/rag_search.md", front); got != "tools" {
		t.Errorf("tool-reference: got %q, want \"tools\"", got)
	}
}

func TestInferDomain_UnknownFallsToGeneral(t *testing.T) {
	front := map[string]string{}
	if got := inferDomain("Ideas/random.md", front); got != "general" {
		t.Errorf("Ideas: got %q, want \"general\"", got)
	}
}

// ── chunkDocument ─────────────────────────────────────────────────────────────

func makeScopeDocFixture() (document, map[string]string, string) {
	body := "Intro paragraph.\n\n## Objetivo\nDescricao do objetivo.\n\n## Criterios\n- item 1\n- item 2\n"
	front := map[string]string{"card_id": "CD-838", "epic_id": "EP-079"}
	base := document{
		ID:     "vault/12-Scope-Docs/CD-838.md",
		Source: "12-Scope-Docs/CD-838.md",
		Text:   body,
		Metadata: map[string]string{
			"namespace":    "vault",
			"content_type": "scope-doc",
			"domain":       "rag",
			"title":        "CD-838",
		},
	}
	return base, front, body
}

func TestChunkDocument_ScopeDocSummaryChunk(t *testing.T) {
	base, front, body := makeScopeDocFixture()
	chunks := chunkDocument(base, "scope-doc", front, body)
	if len(chunks) < 2 {
		t.Fatalf("scope-doc: got %d chunks, want >= 2", len(chunks))
	}
	if chunks[0].Metadata["chunk_type"] != "summary" {
		t.Errorf("chunk[0] chunk_type: got %q, want \"summary\"", chunks[0].Metadata["chunk_type"])
	}
	if !strings.HasSuffix(chunks[0].ID, "#summary") {
		t.Errorf("chunk[0] ID: got %q, want suffix #summary", chunks[0].ID)
	}
}

func TestChunkDocument_ScopeDocSectionChunks(t *testing.T) {
	base, front, body := makeScopeDocFixture()
	chunks := chunkDocument(base, "scope-doc", front, body)
	var sections []document
	for _, c := range chunks {
		if c.Metadata["chunk_type"] == "section" {
			sections = append(sections, c)
		}
	}
	if len(sections) != 2 {
		t.Fatalf("scope-doc: got %d sections, want 2", len(sections))
	}
	if sections[0].Metadata["section_title"] != "Objetivo" {
		t.Errorf("section[0] title: got %q, want \"Objetivo\"", sections[0].Metadata["section_title"])
	}
	if sections[1].Metadata["section_title"] != "Criterios" {
		t.Errorf("section[1] title: got %q, want \"Criterios\"", sections[1].Metadata["section_title"])
	}
}

func TestChunkDocument_DailyNoteIsNil(t *testing.T) {
	base := document{
		ID: "vault/daily/2026-06-20.md", Source: "daily/2026-06-20.md",
		Text: "# Today", Metadata: map[string]string{"content_type": "daily-note"},
	}
	if chunks := chunkDocument(base, "daily-note", nil, base.Text); chunks != nil {
		t.Errorf("daily-note: got %d chunks, want nil", len(chunks))
	}
}

func TestChunkDocument_FullChunkForReference(t *testing.T) {
	body := "Use rag_search for semantic queries."
	base := document{
		ID: "vault/tool-reference/rag_search.md", Source: "tool-reference/rag_search.md",
		Text: body, Metadata: map[string]string{"content_type": "tool-ref", "domain": "tools"},
	}
	chunks := chunkDocument(base, "tool-ref", nil, body)
	if len(chunks) != 1 {
		t.Fatalf("tool-ref: got %d chunks, want 1", len(chunks))
	}
	if chunks[0].Metadata["chunk_type"] != "full" {
		t.Errorf("chunk_type: got %q, want \"full\"", chunks[0].Metadata["chunk_type"])
	}
	if chunks[0].ID != base.ID {
		t.Errorf("ID: got %q, want %q", chunks[0].ID, base.ID)
	}
}

func TestChunkDocument_MetadataInherited(t *testing.T) {
	body := "Content."
	base := document{
		ID: "vault/11-Domain-Reference/rag.md", Source: "11-Domain-Reference/rag.md",
		Text: body,
		Metadata: map[string]string{"namespace": "vault", "content_type": "domain-ref", "domain": "domain", "title": "RAG"},
	}
	chunks := chunkDocument(base, "domain-ref", nil, body)
	if len(chunks) == 0 {
		t.Fatal("expected at least 1 chunk")
	}
	for _, key := range []string{"namespace", "content_type", "domain", "title"} {
		if chunks[0].Metadata[key] == "" {
			t.Errorf("chunk missing inherited key %q", key)
		}
	}
}

func TestChunkDocument_SourcePreservedAcrossChunks(t *testing.T) {
	base, front, body := makeScopeDocFixture()
	chunks := chunkDocument(base, "scope-doc", front, body)
	for i, c := range chunks {
		if c.Source != base.Source {
			t.Errorf("chunk[%d] Source: got %q, want %q", i, c.Source, base.Source)
		}
	}
}
