// Package extractor — lsp_extractor.go
// LSPExtractor wraps the lsp domain functions (regex-based symbol scanning)
// to satisfy domainmap.Extractor. It enriches results with FindReferences edges
// and falls back to a delegate extractor when the LSP scan produces no symbols.
package extractor

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/lsp"
)

// Compile-time interface assertion.
var _ domainmap.Extractor = (*LSPExtractor)(nil)

// lspSymbolFn and its siblings are function types that mirror the lsp package
// signatures. They are fields on LSPExtractor to allow injection in tests.
type lspSymbolFn func(ctx context.Context, query, root string) (lsp.WorkspaceSymbolsResult, error)
type lspDocFn func(ctx context.Context, filePath string) (lsp.DocumentSymbolsResult, error)
type lspRefFn func(ctx context.Context, symbol, filePath string) (lsp.FindReferencesResult, error)
type lspGotoDefFn func(ctx context.Context, symbol, filePath string) (lsp.GotoDefinitionResult, error)

// LSPExtractor implements domainmap.Extractor using the lsp domain functions.
// For each source file discovered via WorkspaceSymbols it:
//  1. Calls DocumentSymbols to get fine-grained symbol list.
//  2. Maps each lsp.Symbol to a domainmap.CodeEntity.
//  3. Calls FindReferences for each symbol within the same file to emit
//     RelationKindReferences edges.
//
// If the workspace scan yields no symbols the fallback extractor is used.
type LSPExtractor struct {
	fallback      domainmap.Extractor
	workspaceSyms lspSymbolFn
	documentSyms  lspDocFn
	findRefs      lspRefFn
	gotoDef       lspGotoDefFn
}

// NewLSPExtractor creates an LSPExtractor backed by the real lsp functions.
// fallback is called when the workspace scan produces zero symbols (e.g. the
// language is not supported by the regex scanner) so callers can chain a
// more capable extractor.
func NewLSPExtractor(fallback domainmap.Extractor) *LSPExtractor {
	return NewLSPExtractorWithFns(fallback, lsp.WorkspaceSymbols, lsp.DocumentSymbols, lsp.FindReferences, lsp.GotoDefinition)
}

// NewLSPExtractorWithFns allows callers (tests) to inject alternative
// implementations of the four lsp scanning functions.
func NewLSPExtractorWithFns(
	fallback domainmap.Extractor,
	wsSyms lspSymbolFn,
	docSyms lspDocFn,
	findRefs lspRefFn,
	gotoDef lspGotoDefFn,
) *LSPExtractor {
	return &LSPExtractor{
		fallback:      fallback,
		workspaceSyms: wsSyms,
		documentSyms:  docSyms,
		findRefs:      findRefs,
		gotoDef:       gotoDef,
	}
}

// Extract satisfies domainmap.Extractor. It scans opts.Root using
// WorkspaceSymbols, refines per file with DocumentSymbols, and emits
// reference relations via FindReferences. The fallback is invoked when the
// LSP scan finds nothing.
func (e *LSPExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	wsResult, err := e.workspaceSyms(ctx, "", opts.Root)
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("lsp_extractor: workspace symbols: %w", err)
	}

	if wsResult.Count == 0 {
		if e.fallback != nil {
			return e.fallback.Extract(ctx, opts)
		}
		return domainmap.ExtractResult{}, nil
	}

	// Group workspace symbols by file so we make one DocumentSymbols call
	// per file instead of one per symbol.
	byFile := make(map[string][]lsp.Symbol, len(wsResult.Symbols))
	for _, s := range wsResult.Symbols {
		byFile[s.File] = append(byFile[s.File], s)
	}

	var result domainmap.ExtractResult
	fqnSet := make(map[string]struct{})

	for filePath, wsSyms := range byFile {
		select {
		case <-ctx.Done():
			return domainmap.ExtractResult{}, ctx.Err()
		default:
		}

		// DocumentSymbols gives the authoritative, ordered list for the file.
		docResult, err := e.documentSyms(ctx, filePath)
		if err != nil {
			// Non-fatal: fall back to the workspace symbols for this file.
			docResult = lsp.DocumentSymbolsResult{Symbols: wsSyms}
		}

		pkg := packageFromPath(filePath)
		ext := filepath.Ext(filePath)
		// Read file lines once per file for inheritance detection.
		fileLines := readFileLines(filePath)

		for _, sym := range docResult.Symbols {
			fqn := buildFQN(pkg, sym.Name)
			if _, seen := fqnSet[fqn]; seen {
				continue
			}
			fqnSet[fqn] = struct{}{}

			entity := domainmap.CodeEntity{
				FQN:         fqn,
				Kind:        lspKindToEntity(sym.Kind),
				Name:        sym.Name,
				Package:     pkg,
				File:        filePath,
				Line:        sym.Line,
				WorkspaceID: opts.WorkspaceID,
			}
			result.Entities = append(result.Entities, entity)

			// Emit reference relations for each usage site within the same file.
			refs, refErr := e.findRefs(ctx, sym.Name, filePath)
			if refErr == nil {
				for _, ref := range refs.References {
					callerFQN := inferCallerFQN(ref.Context, pkg)
					if callerFQN == "" || callerFQN == fqn {
						continue
					}
					rel := domainmap.Relation{
						From:        callerFQN,
						To:          fqn,
						Kind:        domainmap.RelationKindReferences,
						Confidence:  0.6,
						WorkspaceID: opts.WorkspaceID,
					}
					result.Relations = append(result.Relations, rel)
				}
			}

			// Emit inheritance relations via GotoDefinition for cross-file FQN resolution.
			if isInheritableKind(sym.Kind) && sym.Line > 0 && sym.Line <= len(fileLines) {
				parents := extractParentRefs(fileLines[sym.Line-1], ext)
				for _, p := range parents {
					rels := e.resolveInheritanceRelations(ctx, p, sym.Name, pkg, filePath, opts.WorkspaceID)
					result.Relations = append(result.Relations, rels...)
				}
			}
		}
	}

	return result, nil
}

// lspKindToEntity maps an lsp.SymbolKind to the closest domainmap.EntityKind.
func lspKindToEntity(k lsp.SymbolKind) domainmap.EntityKind {
	switch k {
	case lsp.SymbolKindFunction:
		return domainmap.EntityKindFunc
	case lsp.SymbolKindMethod:
		return domainmap.EntityKindMethod
	case lsp.SymbolKindInterface:
		return domainmap.EntityKindInterface
	case lsp.SymbolKindStruct:
		return domainmap.EntityKindStruct
	case lsp.SymbolKindConst:
		return domainmap.EntityKindConst
	case lsp.SymbolKindVar:
		return domainmap.EntityKindVar
	case lsp.SymbolKindClass, lsp.SymbolKindType:
		return domainmap.EntityKindType
	case lsp.SymbolKindPackage:
		return domainmap.EntityKindPackage
	default:
		return domainmap.EntityKindType
	}
}

// packageFromPath infers a package identifier from a file path. For Go files
// it returns the directory base; for other languages it returns the base without
// extension. This is best-effort and used only as a FQN prefix.
func packageFromPath(filePath string) string {
	ext := strings.ToLower(filepath.Ext(filePath))
	if ext == ".go" {
		return filepath.Base(filepath.Dir(filePath))
	}
	base := filepath.Base(filePath)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// buildFQN returns "<pkg>.<name>" as the fully-qualified name.
func buildFQN(pkg, name string) string {
	if pkg == "" {
		return name
	}
	return pkg + "." + name
}

// inferCallerFQN attempts to extract a caller symbol name from a reference
// context line (e.g. "func Foo() { Bar() }" → "pkg.Foo").
// Returns "" when no caller can be inferred so the caller can skip the edge.
func inferCallerFQN(contextLine, pkg string) string {
	t := strings.TrimSpace(contextLine)
	// Go: "func Name(" or "func (r Recv) Name("
	if rest, ok := strings.CutPrefix(t, "func "); ok {
		// Skip receiver "(r T)" if present.
		if strings.HasPrefix(rest, "(") {
			if idx := strings.Index(rest, ")"); idx >= 0 {
				rest = strings.TrimSpace(rest[idx+1:])
			}
		}
		if idx := strings.IndexAny(rest, "( \t"); idx > 0 {
			return buildFQN(pkg, rest[:idx])
		}
	}
	return ""
}
