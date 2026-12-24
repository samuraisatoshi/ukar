package lsp_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/lsp"
)

// requireGopls skips the test when gopls is not installed.
func requireGopls(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("gopls"); err != nil {
		t.Skip("gopls not found in PATH; skipping LSP integration test")
	}
}

// writeGoFile creates a temporary directory with a minimal Go module and source
// file. A go.mod is written so that gopls can resolve definitions properly.
// Returns the directory path and source file path.
func writeGoFile(t *testing.T, content string) (dir, file string) {
	t.Helper()
	dir = t.TempDir()

	// go.mod — required so gopls treats the dir as a valid module.
	gomod := "module sample\n\ngo 1.21\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatalf("writeGoFile: write go.mod: %v", err)
	}

	file = filepath.Join(dir, "sample.go")
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatalf("writeGoFile: write source: %v", err)
	}
	return dir, file
}

const sampleGoSource = `package sample

import "fmt"

// Hello prints a greeting.
func Hello(name string) string {
	return fmt.Sprintf("Hello, %s!", name)
}

// World is an alias kept for compatibility.
func World() string {
	return Hello("world")
}
`

// ── DocumentSymbols ───────────────────────────────────────────────────────────

func TestDocumentSymbols_LSP(t *testing.T) {
	requireGopls(t)

	_, file := writeGoFile(t, sampleGoSource)

	result, err := lsp.DocumentSymbols(context.Background(), file)
	if err != nil {
		t.Fatalf("DocumentSymbols: %v", err)
	}
	if result.File != file {
		t.Errorf("File = %q, want %q", result.File, file)
	}
	if result.Count == 0 {
		t.Error("expected at least one symbol, got 0")
	}

	found := false
	for _, sym := range result.Symbols {
		if sym.Name == "Hello" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("symbol Hello not found in %v", result.Symbols)
	}
}

// ── WorkspaceSymbols ──────────────────────────────────────────────────────────

func TestWorkspaceSymbols_LSP(t *testing.T) {
	requireGopls(t)

	dir, _ := writeGoFile(t, sampleGoSource)

	result, err := lsp.WorkspaceSymbols(context.Background(), "Hello", dir)
	if err != nil {
		t.Fatalf("WorkspaceSymbols: %v", err)
	}
	if result.Count == 0 {
		t.Error("expected at least one symbol matching 'Hello', got 0")
	}
}

func TestWorkspaceSymbols_EmptyQuery_LSP(t *testing.T) {
	requireGopls(t)

	dir, _ := writeGoFile(t, sampleGoSource)

	result, err := lsp.WorkspaceSymbols(context.Background(), "", dir)
	if err != nil {
		t.Fatalf("WorkspaceSymbols: %v", err)
	}
	if result.Count == 0 {
		t.Error("expected symbols with empty query, got 0")
	}
}

// ── FindReferences ────────────────────────────────────────────────────────────

func TestFindReferences_LSP(t *testing.T) {
	requireGopls(t)

	_, file := writeGoFile(t, sampleGoSource)

	result, err := lsp.FindReferences(context.Background(), "Hello", file)
	if err != nil {
		t.Fatalf("FindReferences: %v", err)
	}
	if result.Symbol != "Hello" {
		t.Errorf("Symbol = %q, want Hello", result.Symbol)
	}
	// LSP should return at least the call site in World().
	if result.Count == 0 {
		t.Error("expected at least one reference to Hello, got 0")
	}
}

// ── GotoDefinition ────────────────────────────────────────────────────────────

func TestGotoDefinition_LSP(t *testing.T) {
	requireGopls(t)

	_, file := writeGoFile(t, sampleGoSource)

	result, err := lsp.GotoDefinition(context.Background(), "Hello", file)
	if err != nil {
		t.Fatalf("GotoDefinition: %v", err)
	}
	if result.Symbol != "Hello" {
		t.Errorf("Symbol = %q, want Hello", result.Symbol)
	}
	if !result.Found {
		t.Error("expected definition to be found, got Found=false")
	}
	if result.Definition == nil {
		t.Fatal("Definition is nil")
	}
	if result.Definition.Line == 0 {
		t.Error("Definition.Line is 0, expected a valid line number")
	}
}
