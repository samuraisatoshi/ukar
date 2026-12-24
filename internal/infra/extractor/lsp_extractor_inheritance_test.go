package extractor_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/lsp"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

// newInheritanceExtractor builds a fully-wired LSPExtractor for inheritance tests.
// wsSyms returns one symbol for the given file; docSyms returns the same symbol.
// gotoDef returns a definition in defFile with the given preview line.
func newInheritanceExtractor(
	t *testing.T,
	sym lsp.Symbol,
	defFile, defPreview string,
) *extractor.LSPExtractor {
	t.Helper()
	wsSymsFn := func(_ context.Context, _, _ string) (lsp.WorkspaceSymbolsResult, error) {
		return lsp.WorkspaceSymbolsResult{Symbols: []lsp.Symbol{sym}, Count: 1}, nil
	}
	docSymsFn := func(_ context.Context, _ string) (lsp.DocumentSymbolsResult, error) {
		return lsp.DocumentSymbolsResult{Symbols: []lsp.Symbol{sym}, Count: 1}, nil
	}
	noRefs := func(_ context.Context, _, _ string) (lsp.FindReferencesResult, error) {
		return lsp.FindReferencesResult{}, nil
	}
	gotoDefFn := func(_ context.Context, _, _ string) (lsp.GotoDefinitionResult, error) {
		return lsp.GotoDefinitionResult{
			Symbol: sym.Name,
			Found:  defFile != "",
			Definition: func() *lsp.Definition {
				if defFile == "" {
					return nil
				}
				return &lsp.Definition{File: defFile, Line: 1, Preview: defPreview}
			}(),
		}, nil
	}
	return extractor.NewLSPExtractorWithFns(nil, wsSymsFn, docSymsFn, noRefs, gotoDefFn)
}

// writeTemp writes content to dir/filename and returns the full path.
func writeTemp(t *testing.T, dir, filename, content string) string {
	t.Helper()
	p := filepath.Join(dir, filename)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("writeTemp: %v", err)
	}
	return p
}

// findRelKind returns the first relation of kind k, or nil.
func findRelKind(rels []domainmap.Relation, kind domainmap.RelationKind) *domainmap.Relation {
	for i := range rels {
		if rels[i].Kind == kind {
			return &rels[i]
		}
	}
	return nil
}

// ── TypeScript ────────────────────────────────────────────────────────────────

// TestLSPInheritance_TypeScript_Extends: class AuthService extends BaseService.
func TestLSPInheritance_TypeScript_Extends(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := writeTemp(t, dir, "auth.ts",
		"export class AuthService extends BaseService implements IAuth {\n}\n")
	defDir := t.TempDir()
	defPath := writeTemp(t, defDir, "base.ts", "export class BaseService {}\n")

	sym := lsp.Symbol{Name: "AuthService", Kind: lsp.SymbolKindClass, File: srcPath, Line: 1}
	ext := newInheritanceExtractor(t, sym, defPath, "export class BaseService {}")

	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "ws"})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	rel := findRelKind(res.Relations, domainmap.RelationKindExtends)
	if rel == nil {
		t.Fatal("expected RelationKindExtends, not found")
	}
	if rel.From != "auth.AuthService" {
		t.Errorf("From = %q, want auth.AuthService", rel.From)
	}
	if rel.To != "base.BaseService" {
		t.Errorf("To = %q, want base.BaseService", rel.To)
	}
}

// TestLSPInheritance_TypeScript_Implements: class AuthService implements IAuth.
func TestLSPInheritance_TypeScript_Implements(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := writeTemp(t, dir, "auth.ts",
		"export class AuthService implements IAuth {\n}\n")
	defDir := t.TempDir()
	defPath := writeTemp(t, defDir, "iauth.ts", "export interface IAuth {}\n")

	sym := lsp.Symbol{Name: "AuthService", Kind: lsp.SymbolKindClass, File: srcPath, Line: 1}
	ext := newInheritanceExtractor(t, sym, defPath, "export interface IAuth {}")

	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "ws"})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	rel := findRelKind(res.Relations, domainmap.RelationKindImplements)
	if rel == nil {
		t.Fatal("expected RelationKindImplements, not found")
	}
	if rel.To != "iauth.IAuth" {
		t.Errorf("To = %q, want iauth.IAuth", rel.To)
	}
}

// ── Kotlin ────────────────────────────────────────────────────────────────────

// TestLSPInheritance_Kotlin_Extends: class Impl : Base().
func TestLSPInheritance_Kotlin_Extends(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := writeTemp(t, dir, "Impl.kt",
		"class UserImpl(db: DB) : BaseRepo(), UserRepo {\n}\n")
	defDir := t.TempDir()
	defPath := writeTemp(t, defDir, "Base.kt", "open class BaseRepo {}\n")

	sym := lsp.Symbol{Name: "UserImpl", Kind: lsp.SymbolKindClass, File: srcPath, Line: 1}
	ext := newInheritanceExtractor(t, sym, defPath, "open class BaseRepo {}")

	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "ws"})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	if findRelKind(res.Relations, domainmap.RelationKindExtends) == nil {
		t.Error("expected RelationKindExtends for Kotlin class with constructor call")
	}
	if findRelKind(res.Relations, domainmap.RelationKindImplements) == nil {
		t.Error("expected RelationKindImplements for Kotlin interface (no parens)")
	}
}

// ── Python ────────────────────────────────────────────────────────────────────

// TestLSPInheritance_Python_ExtendsClass: class Dog(Animal): → RelationKindExtends.
func TestLSPInheritance_Python_ExtendsClass(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := writeTemp(t, dir, "models.py", "class Dog(Animal):\n    pass\n")
	defDir := t.TempDir()
	defPath := writeTemp(t, defDir, "base.py", "class Animal:\n    pass\n")

	sym := lsp.Symbol{Name: "Dog", Kind: lsp.SymbolKindClass, File: srcPath, Line: 1}
	ext := newInheritanceExtractor(t, sym, defPath, "class Animal:")

	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "ws"})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	if findRelKind(res.Relations, domainmap.RelationKindExtends) == nil {
		t.Error("expected RelationKindExtends for Python single-parent inheritance")
	}
}

// TestLSPInheritance_Python_ImplementsProtocol: class Foo(Protocol): → implements.
func TestLSPInheritance_Python_ImplementsProtocol(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := writeTemp(t, dir, "services.py", "class AuthService(IService):\n    pass\n")
	defDir := t.TempDir()
	defPath := writeTemp(t, defDir, "iservice.py", "class IService(Protocol):\n    pass\n")

	sym := lsp.Symbol{Name: "AuthService", Kind: lsp.SymbolKindClass, File: srcPath, Line: 1}
	// Preview looks like a protocol/abstract → kindFromPreview should flip to Implements.
	ext := newInheritanceExtractor(t, sym, defPath, "class IService(Protocol):")

	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "ws"})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	if findRelKind(res.Relations, domainmap.RelationKindImplements) == nil {
		t.Error("expected RelationKindImplements when parent preview contains 'Protocol'")
	}
}

// ── Go ────────────────────────────────────────────────────────────────────────

// TestLSPInheritance_Go_InterfaceEmbed: type Reader interface { io.Reader }.
func TestLSPInheritance_Go_InterfaceEmbed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := writeTemp(t, dir, "iface.go",
		"package iface\ntype ReadWriter interface { Reader; Writer }\n")
	defDir := t.TempDir()
	defPath := writeTemp(t, defDir, "reader.go", "package iface\ntype Reader interface {}\n")

	sym := lsp.Symbol{Name: "ReadWriter", Kind: lsp.SymbolKindInterface, File: srcPath, Line: 2}
	ext := newInheritanceExtractor(t, sym, defPath, "type Reader interface {}")

	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "ws"})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	if findRelKind(res.Relations, domainmap.RelationKindEmbeds) == nil {
		t.Error("expected RelationKindEmbeds for Go interface composition")
	}
}

// ── no-op GotoDefinition ──────────────────────────────────────────────────────

// TestLSPInheritance_FallbackFQN: when GotoDefinition returns Found=false,
// the parent FQN is built using the same package as the child (best-effort).
func TestLSPInheritance_FallbackFQN(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := writeTemp(t, dir, "auth.ts",
		"export class AuthService extends BaseService {\n}\n")

	sym := lsp.Symbol{Name: "AuthService", Kind: lsp.SymbolKindClass, File: srcPath, Line: 1}
	// defFile="" → GotoDefinition returns Found=false → fallback same-pkg FQN.
	ext := newInheritanceExtractor(t, sym, "", "")

	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "ws"})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	rel := findRelKind(res.Relations, domainmap.RelationKindExtends)
	if rel == nil {
		t.Fatal("expected RelationKindExtends even when GotoDefinition fails")
	}
	// Fallback: both child and parent are in the "auth" pseudo-package.
	if rel.To != "auth.BaseService" {
		t.Errorf("To = %q, want auth.BaseService (same-pkg fallback)", rel.To)
	}
}
