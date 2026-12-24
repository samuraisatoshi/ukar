package filemanager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTempFile creates a file with content inside t.TempDir() and returns its
// absolute path.
func writeTempFile(t *testing.T, name, content string) string {
	t.Helper()
	dir := t.TempDir()
	abs := filepath.Join(dir, name)
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	return abs
}

func readFile(t *testing.T, absPath string) string {
	t.Helper()
	b, err := os.ReadFile(absPath)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	return string(b)
}

// ── EditLines: expectedLastLine anti-drift guard ────────────────────────────

func TestEditLines_ExpectedLastLineDriftRejected(t *testing.T) {
	abs := writeTempFile(t, "f.go", "line1\nline2\nline3\nline4\n")

	_, err := EditLines(abs, 2, 3, "REPLACED", "line2", "WRONG-EXPECTED-LAST-LINE")
	if err == nil {
		t.Fatal("expected error on expected_last_line drift, got nil")
	}
	if !strings.Contains(err.Error(), "drift") {
		t.Errorf("expected a drift error, got: %v", err)
	}
	// File must be untouched — a rejected edit must never partially apply.
	if got := readFile(t, abs); got != "line1\nline2\nline3\nline4\n" {
		t.Errorf("file was modified despite rejected edit: %q", got)
	}
}

func TestEditLines_ExpectedFirstAndLastLineMatch_Succeeds(t *testing.T) {
	abs := writeTempFile(t, "f.go", "line1\nline2\nline3\nline4\n")

	_, err := EditLines(abs, 2, 3, "REPLACED", "line2", "line3")
	if err != nil {
		t.Fatalf("EditLines with matching guards failed: %v", err)
	}
	want := "line1\nREPLACED\nline4\n"
	if got := readFile(t, abs); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// ── EditSymbol: Tier 1 (domain map) full-body replacement ───────────────────

func TestEditSymbol_DomainMapTier_ReplacesFullBody(t *testing.T) {
	src := "package pkg\n" + // line 1
		"\n" + // line 2
		"func Foo() string {\n" + // line 3
		"\treturn \"old\"\n" + // line 4
		"}\n" + // line 5
		"\n" + // line 6
		"func Bar() {}\n" // line 7
	abs := writeTempFile(t, "f.go", src)

	domainMap := func(workspaceID, filePath string) ([]DomainMapSymbolInfo, error) {
		return []DomainMapSymbolInfo{
			{Name: "Foo", Kind: "func", FQN: "pkg.Foo", StartLine: 3, EndLine: 5},
		}, nil
	}
	resolver := NewSymbolResolver(domainMap, nil)

	result, err := EditSymbol(abs, "ws1", "Foo", "", "", "func Foo() string {\n\treturn \"new\"\n}", resolver)
	if err != nil {
		t.Fatalf("EditSymbol: %v", err)
	}
	if result.Resolution != ResolutionDomainMap {
		t.Errorf("Resolution = %q, want %q", result.Resolution, ResolutionDomainMap)
	}
	got := readFile(t, abs)
	if strings.Contains(got, "old") {
		t.Errorf("old body not fully replaced — old content still present: %q", got)
	}
	if !strings.Contains(got, "new") {
		t.Errorf("new body not present: %q", got)
	}
	if !strings.Contains(got, "func Bar() {}") {
		t.Errorf("unrelated symbol Bar was corrupted: %q", got)
	}
}

// ── EditSymbol: falls back to Tier 2 (LSP) when domain map has no usable match ─

func TestEditSymbol_FallsBackToLSP_WhenDomainMapEndLineZero(t *testing.T) {
	src := "package pkg\n" +
		"\n" +
		"func Foo() string {\n" + // line 3
		"\treturn \"old\"\n" +
		"}\n"
	abs := writeTempFile(t, "f.go", src)

	// Domain map has an entry but EndLine==0 (file never analyzed for spans,
	// or a language with no reliable end-of-block extraction) — must fall to Tier 2.
	domainMap := func(workspaceID, filePath string) ([]DomainMapSymbolInfo, error) {
		return []DomainMapSymbolInfo{
			{Name: "Foo", Kind: "func", FQN: "pkg.Foo", StartLine: 3, EndLine: 0},
		}, nil
	}
	lsp := func(filePath string) ([]SymbolInfo, error) {
		return []SymbolInfo{{Name: "Foo", Kind: "func", StartLine: 3}}, nil
	}
	resolver := NewSymbolResolver(domainMap, lsp)

	result, err := EditSymbol(abs, "ws1", "Foo", "", "", "func Foo() string {", resolver)
	if err != nil {
		t.Fatalf("EditSymbol: %v", err)
	}
	if result.Resolution != ResolutionLSPFallback {
		t.Errorf("Resolution = %q, want %q", result.Resolution, ResolutionLSPFallback)
	}
	// Tier 2 behaviour is unchanged: only the declaration line is replaced —
	// the old body line ("old") must still be present below it.
	got := readFile(t, abs)
	if !strings.Contains(got, "old") {
		t.Errorf("Tier 2 fallback must preserve old single-line-replace behaviour, got: %q", got)
	}
}

// ── EditSymbol: disambiguation via container ────────────────────────────────

func TestEditSymbol_Disambiguation_ViaContainer(t *testing.T) {
	src := "package pkg\n" +
		"\n" +
		"func (f *Foo) Bar() string {\n" + // line 3
		"\treturn \"foo-bar\"\n" +
		"}\n" +
		"\n" +
		"func (b *Baz) Bar() string {\n" + // line 7
		"\treturn \"baz-bar\"\n" +
		"}\n"
	abs := writeTempFile(t, "f.go", src)

	domainMap := func(workspaceID, filePath string) ([]DomainMapSymbolInfo, error) {
		return []DomainMapSymbolInfo{
			{Name: "Bar", Kind: "method", FQN: "pkg.Foo.Bar", StartLine: 3, EndLine: 5},
			{Name: "Bar", Kind: "method", FQN: "pkg.Baz.Bar", StartLine: 7, EndLine: 9},
		}, nil
	}
	resolver := NewSymbolResolver(domainMap, nil)

	// Without container: ambiguous.
	if _, err := resolver.Resolve("ws1", abs, "Bar", "", ""); err == nil {
		t.Fatal("expected ambiguous error without container, got nil")
	} else if !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("expected an ambiguous error, got: %v", err)
	}

	// With container="Baz": resolves the second Bar, not the first.
	resolved, err := resolver.Resolve("ws1", abs, "Bar", "", "Baz")
	if err != nil {
		t.Fatalf("Resolve with container: %v", err)
	}
	if resolved.StartLine != 7 {
		t.Errorf("StartLine = %d, want 7 (the Baz.Bar, not Foo.Bar)", resolved.StartLine)
	}
}

// ── EditSymbol: stale domain-map position errors instead of corrupting ─────

func TestEditSymbol_StaleResolution_ErrorsWithoutCorrupting(t *testing.T) {
	src := "package pkg\n\nfunc Foo() {}\n"
	abs := writeTempFile(t, "f.go", src)

	// Domain map claims Foo is at line 10 — stale relative to this 3-line file.
	domainMap := func(workspaceID, filePath string) ([]DomainMapSymbolInfo, error) {
		return []DomainMapSymbolInfo{
			{Name: "Foo", Kind: "func", FQN: "pkg.Foo", StartLine: 10, EndLine: 12},
		}, nil
	}
	resolver := NewSymbolResolver(domainMap, nil)

	_, err := EditSymbol(abs, "ws1", "Foo", "", "", "func Foo() { /* new */ }", resolver)
	if err == nil {
		t.Fatal("expected an error for a stale/out-of-range resolved position, got nil")
	}
	if got := readFile(t, abs); got != src {
		t.Errorf("file was modified despite a stale resolution error: %q", got)
	}
}
