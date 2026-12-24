package chunker_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
)

// ── WindowChunker ─────────────────────────────────────────────────────────────

func TestWindowChunker_Markdown_HeaderSplit(t *testing.T) {
	wc := chunker.NewWindowChunker()

	md := "# Intro\nsome text\n## Details\nmore text\n### Sub\ndeep text"
	doc := rag.Document{
		ID: "doc1", Text: md,
		Metadata: map[string]string{"ext": ".md"},
	}
	chunks := wc.Chunk(doc)
	if len(chunks) != 3 {
		t.Fatalf("expected 3 header chunks, got %d", len(chunks))
	}
	if !containsStr(chunks[0].Text, "# Intro") {
		t.Error("first chunk should contain the H1 heading")
	}
	if !containsStr(chunks[1].Text, "## Details") {
		t.Error("second chunk should contain H2 heading")
	}
}

func TestWindowChunker_Markdown_NoHeadings(t *testing.T) {
	wc := chunker.NewWindowChunker()
	doc := rag.Document{
		ID: "doc2", Text: "plain markdown text without headings",
		Metadata: map[string]string{"ext": ".md"},
	}
	chunks := wc.Chunk(doc)
	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk for headingless markdown, got %d", len(chunks))
	}
}

func TestWindowChunker_YAML_AdaptiveSize(t *testing.T) {
	wc := chunker.NewWindowChunker()
	// 500 chars — should produce multiple chunks with size=200
	text := make([]byte, 500)
	for i := range text {
		text[i] = 'a'
	}
	doc := rag.Document{
		ID: "doc3", Text: string(text),
		Metadata: map[string]string{"ext": ".yaml"},
	}
	chunks := wc.Chunk(doc)
	if len(chunks) < 2 {
		t.Errorf("expected multiple chunks for 500-char yaml, got %d", len(chunks))
	}
	for _, ch := range chunks {
		if len([]rune(ch.Text)) > 200 {
			t.Errorf("chunk exceeds yaml size=200: %d", len([]rune(ch.Text)))
		}
	}
}

func TestWindowChunker_Default_FallsThrough(t *testing.T) {
	wc := chunker.NewWindowChunker()
	doc := rag.Document{
		ID: "doc4", Text: "some unknown extension file content",
		Metadata: map[string]string{"ext": ".xyz"},
	}
	chunks := wc.Chunk(doc)
	if len(chunks) == 0 {
		t.Error("expected at least one chunk for unknown extension")
	}
}

func TestWindowChunker_Empty_ReturnsNil(t *testing.T) {
	wc := chunker.NewWindowChunker()
	doc := rag.Document{ID: "doc5", Text: "", Metadata: map[string]string{"ext": ".md"}}
	if got := wc.Chunk(doc); got != nil {
		t.Errorf("expected nil, got %v", got)
	}
}

// ── EntityChunker ─────────────────────────────────────────────────────────────

func TestEntityChunker_WithEntities_OneChunkPerEntity(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "service.go")
	content := "package main\n\nfunc A() {}\n\nfunc B() {}\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	entities := []domainmap.CodeEntity{
		{FQN: "main.A", Kind: domainmap.EntityKindFunc, Name: "A", File: path, Line: 3},
		{FQN: "main.B", Kind: domainmap.EntityKindFunc, Name: "B", File: path, Line: 5},
	}

	ec := chunker.NewEntityChunker()
	chunks, err := ec.ChunkWithEntities("doc-svc", path, entities)
	if err != nil {
		t.Fatalf("ChunkWithEntities: %v", err)
	}
	if len(chunks) != 2 {
		t.Fatalf("expected 2 chunks, got %d", len(chunks))
	}
	if chunks[0].EntityFQN != "main.A" {
		t.Errorf("chunk[0].EntityFQN = %q, want main.A", chunks[0].EntityFQN)
	}
	if chunks[1].EntityFQN != "main.B" {
		t.Errorf("chunk[1].EntityFQN = %q, want main.B", chunks[1].EntityFQN)
	}
}

func TestEntityChunker_NoEntities_FallsBack(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mini.go")
	if err := os.WriteFile(path, []byte("package main\n\nfunc Foo() {}\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	ec := chunker.NewEntityChunker()
	chunks, err := ec.ChunkWithEntities("doc-mini", path, nil)
	if err != nil {
		t.Fatalf("ChunkWithEntities: %v", err)
	}
	if len(chunks) == 0 {
		t.Error("expected fallback chunks, got none")
	}
}

func TestEntityChunker_BoundedContext_Inferred(t *testing.T) {
	dir := t.TempDir()
	domainDir := filepath.Join(dir, "internal", "domain", "rag")
	if err := os.MkdirAll(domainDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(domainDir, "rag.go")
	if err := os.WriteFile(path, []byte("package rag\n\nfunc Search() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	entities := []domainmap.CodeEntity{
		{FQN: "rag.Search", Kind: domainmap.EntityKindFunc, Name: "Search", File: path, Line: 3},
	}

	ec := chunker.NewEntityChunker()
	chunks, err := ec.ChunkWithEntities("doc-rag", path, entities)
	if err != nil {
		t.Fatalf("ChunkWithEntities: %v", err)
	}
	if len(chunks) == 0 {
		t.Fatal("expected 1 chunk")
	}
	if chunks[0].BoundedContext == "" {
		t.Error("expected BoundedContext to be inferred from domain path")
	}
}

// ── InferBoundedContext ───────────────────────────────────────────────────────

func TestInferBoundedContext(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"/proj/internal/domain/rag/rag.go", "rag"},
		{"/proj/internal/domain/agentops/service.go", "agentops"},
		{"/proj/internal/application/service.go", "application"},
		{"/proj/internal/infra/chunker/chunk.go", "infrastructure"},
		{"/proj/cmd/main.go", ""},
	}
	for _, tc := range cases {
		got := chunker.InferBoundedContext(tc.path)
		if got != tc.want {
			t.Errorf("InferBoundedContext(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

// ── FileIndexRegistry ─────────────────────────────────────────────────────────

func TestFileIndexRegistry_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, ".ukar", "chunk-index.json")

	// Create a dummy file to stat.
	target := filepath.Join(dir, "service.go")
	if err := os.WriteFile(target, []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}

	reg, err := chunker.NewFileIndexRegistry(manifestPath)
	if err != nil {
		t.Fatalf("NewFileIndexRegistry: %v", err)
	}

	// Initially stale.
	stale, err := reg.IsStale(target)
	if err != nil {
		t.Fatalf("IsStale: %v", err)
	}
	if !stale {
		t.Error("new file should be stale")
	}

	// Record it.
	if err := reg.Record(target, []string{"chunk-1", "chunk-2"}); err != nil {
		t.Fatalf("Record: %v", err)
	}

	// Should not be stale now (mtime unchanged).
	stale, err = reg.IsStale(target)
	if err != nil {
		t.Fatalf("IsStale: %v", err)
	}
	if stale {
		t.Error("file should not be stale immediately after Record")
	}

	// Reload registry from disk — simulates a new process.
	reg2, err := chunker.NewFileIndexRegistry(manifestPath)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	ids := reg2.StaleChunkIDs(target)
	if len(ids) != 2 {
		t.Errorf("expected 2 stale chunk IDs, got %d", len(ids))
	}
}

func TestFileIndexRegistry_Remove(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "chunk-index.json")
	target := filepath.Join(dir, "file.go")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	reg, _ := chunker.NewFileIndexRegistry(manifestPath)
	_ = reg.Record(target, []string{"c1", "c2"})

	ids, err := reg.Remove(target)
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if len(ids) != 2 {
		t.Errorf("expected 2 IDs from Remove, got %d", len(ids))
	}
	if len(reg.StaleChunkIDs(target)) != 0 {
		t.Error("after Remove, StaleChunkIDs should be empty")
	}
}

// ── helpers ───────────────────────────────────────────────────────────────────

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 ||
		func() bool {
			for i := 0; i+len(sub) <= len(s); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
			return false
		}())
}
