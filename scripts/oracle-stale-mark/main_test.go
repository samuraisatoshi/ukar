package main

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestExtractToolNames_FindsToolFromChangedHandlerFile is the acceptance-
// criteria-1 fixture: a Go source file whose only change is a new
// `mux.HandleFunc("POST /tools/exemplo.tool", ...)` route registration must
// yield exactly that tool name — the same false-negative-never-acceptable
// bar the real commit hook depends on.
func TestExtractToolNames_FindsToolFromChangedHandlerFile(t *testing.T) {
	fixture := filepath.Join(t.TempDir(), "exemplo_handler.go")
	const src = `package httpapi

import "net/http"

type ExemploHandlers struct{}

func (h *ExemploHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/exemplo.tool", h.handleExemplo)
}

func (h *ExemploHandlers) handleExemplo(w http.ResponseWriter, r *http.Request) {}
`
	if err := os.WriteFile(fixture, []byte(src), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	got := extractToolNames([]string{fixture})
	if len(got) != 1 || got[0] != "exemplo.tool" {
		t.Fatalf("extractToolNames = %v, want [exemplo.tool]", got)
	}
}

// TestExtractToolNames_MultipleFilesDedupsAndSorts covers the multi-file,
// multi-route case a real commit routinely produces.
func TestExtractToolNames_MultipleFilesDedupsAndSorts(t *testing.T) {
	dir := t.TempDir()
	fileA := filepath.Join(dir, "a.go")
	fileB := filepath.Join(dir, "b.go")
	os.WriteFile(fileA, []byte(`mux.HandleFunc("POST /tools/b.tool", h1)
mux.HandleFunc("GET /tools/a.tool", h2)`), 0o644)
	os.WriteFile(fileB, []byte(`mux.HandleFunc("POST /tools/b.tool", h3)`), 0o644)

	got := extractToolNames([]string{fileA, fileB})
	sort.Strings(got)
	if len(got) != 2 || got[0] != "a.tool" || got[1] != "b.tool" {
		t.Fatalf("extractToolNames = %v, want [a.tool b.tool] (deduped across files)", got)
	}
}

// TestExtractToolNames_NoRouteLiteral_NoFalsePositive covers the common
// case (most commits don't touch a route literal at all) — must return
// empty, not fabricate a tool name.
func TestExtractToolNames_NoRouteLiteral_NoFalsePositive(t *testing.T) {
	fixture := filepath.Join(t.TempDir(), "unrelated.go")
	os.WriteFile(fixture, []byte("package foo\n\nfunc Bar() int { return 1 }\n"), 0o644)

	got := extractToolNames([]string{fixture})
	if len(got) != 0 {
		t.Fatalf("extractToolNames = %v, want empty (no route literal in file)", got)
	}
}

// TestExtractToolNames_UnreadableFileSkippedSilently covers a deleted file
// in the changed-files list (git diff can report deletions) — must not
// error out the whole scan.
func TestExtractToolNames_UnreadableFileSkippedSilently(t *testing.T) {
	got := extractToolNames([]string{filepath.Join(t.TempDir(), "does-not-exist.go")})
	if len(got) != 0 {
		t.Fatalf("extractToolNames = %v, want empty for unreadable file", got)
	}
}
