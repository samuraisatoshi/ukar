package extractor_test

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/lsp"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

// stubLSPExtractor builds an LSPExtractor with injected stubs via the
// exported constructor + option pattern. Because NewLSPExtractor uses real
// lsp functions, tests that need to control behaviour call a package-level
// test helper that wires the stubs via the unexported fields — we expose this
// through the _test-only helper below.

// newTestLSPExtractor is a test-only factory that bypasses the real lsp
// functions, allowing pure unit tests with no filesystem access.
func newTestLSPExtractor(
	fallback domainmap.Extractor,
	wsSyms func(ctx context.Context, query, root string) (lsp.WorkspaceSymbolsResult, error),
	docSyms func(ctx context.Context, filePath string) (lsp.DocumentSymbolsResult, error),
	findRefs func(ctx context.Context, symbol, filePath string) (lsp.FindReferencesResult, error),
) *extractor.LSPExtractor {
	noopGotoDef := func(_ context.Context, _, _ string) (lsp.GotoDefinitionResult, error) {
		return lsp.GotoDefinitionResult{Found: false}, nil
	}
	return extractor.NewLSPExtractorWithFns(fallback, wsSyms, docSyms, findRefs, noopGotoDef)
}

// ── TestLSPExtractor_NoSymbols_FallsBack ────────────────────────────────────

func TestLSPExtractor_NoSymbols_FallsBack(t *testing.T) {
	fallbackCalled := false
	fb := &fakeFallback{fn: func() (domainmap.ExtractResult, error) {
		fallbackCalled = true
		return domainmap.ExtractResult{
			Entities: []domainmap.CodeEntity{{FQN: "fb.Ent", Kind: domainmap.EntityKindFunc, Name: "Ent"}},
		}, nil
	}}

	ext := newTestLSPExtractor(
		fb,
		func(_ context.Context, _, _ string) (lsp.WorkspaceSymbolsResult, error) {
			return lsp.WorkspaceSymbolsResult{}, nil
		},
		func(_ context.Context, _ string) (lsp.DocumentSymbolsResult, error) {
			return lsp.DocumentSymbolsResult{}, nil
		},
		func(_ context.Context, _, _ string) (lsp.FindReferencesResult, error) {
			return lsp.FindReferencesResult{}, nil
		},
	)

	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: "/tmp", WorkspaceID: "ws1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !fallbackCalled {
		t.Error("expected fallback to be called when workspace scan returns 0 symbols")
	}
	if len(res.Entities) != 1 {
		t.Errorf("expected 1 fallback entity, got %d", len(res.Entities))
	}
}

// ── TestLSPExtractor_SymbolsMapped ──────────────────────────────────────────

func TestLSPExtractor_SymbolsMapped(t *testing.T) {
	ext := newTestLSPExtractor(
		nil,
		func(_ context.Context, _, _ string) (lsp.WorkspaceSymbolsResult, error) {
			return lsp.WorkspaceSymbolsResult{
				Symbols: []lsp.Symbol{
					{Name: "Foo", Kind: lsp.SymbolKindFunction, File: "/proj/pkg/foo.go", Line: 3},
				},
				Count: 1,
			}, nil
		},
		func(_ context.Context, _ string) (lsp.DocumentSymbolsResult, error) {
			return lsp.DocumentSymbolsResult{
				Symbols: []lsp.Symbol{
					{Name: "Foo", Kind: lsp.SymbolKindFunction, File: "/proj/pkg/foo.go", Line: 3},
				},
				Count: 1,
			}, nil
		},
		func(_ context.Context, _, _ string) (lsp.FindReferencesResult, error) {
			return lsp.FindReferencesResult{References: []lsp.Reference{}}, nil
		},
	)

	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: "/proj", WorkspaceID: "ws2"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Entities) != 1 {
		t.Fatalf("expected 1 entity, got %d", len(res.Entities))
	}
	if res.Entities[0].FQN != "pkg.Foo" {
		t.Errorf("FQN = %q, want pkg.Foo", res.Entities[0].FQN)
	}
	if res.Entities[0].Kind != domainmap.EntityKindFunc {
		t.Errorf("Kind = %q, want func", res.Entities[0].Kind)
	}
	if res.Entities[0].WorkspaceID != "ws2" {
		t.Errorf("WorkspaceID = %q, want ws2", res.Entities[0].WorkspaceID)
	}
}

// ── TestLSPExtractor_RefsEmitted ────────────────────────────────────────────

func TestLSPExtractor_RefsEmitted(t *testing.T) {
	ext := newTestLSPExtractor(
		nil,
		func(_ context.Context, _, _ string) (lsp.WorkspaceSymbolsResult, error) {
			return lsp.WorkspaceSymbolsResult{
				Symbols: []lsp.Symbol{{Name: "Bar", Kind: lsp.SymbolKindFunction, File: "/p/a.go", Line: 5}},
				Count:   1,
			}, nil
		},
		func(_ context.Context, _ string) (lsp.DocumentSymbolsResult, error) {
			return lsp.DocumentSymbolsResult{
				Symbols: []lsp.Symbol{{Name: "Bar", Kind: lsp.SymbolKindFunction, File: "/p/a.go", Line: 5}},
				Count:   1,
			}, nil
		},
		func(_ context.Context, sym, _ string) (lsp.FindReferencesResult, error) {
			if sym == "Bar" {
				return lsp.FindReferencesResult{
					References: []lsp.Reference{
						{File: "/p/a.go", Line: 10, Context: "func Caller() { Bar() }"},
					},
				}, nil
			}
			return lsp.FindReferencesResult{}, nil
		},
	)

	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: "/p", WorkspaceID: "ws3"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Relations) == 0 {
		t.Fatal("expected at least one relation, got none")
	}
	rel := res.Relations[0]
	if rel.To != "p.Bar" {
		t.Errorf("relation.To = %q, want p.Bar", rel.To)
	}
	if rel.From != "p.Caller" {
		t.Errorf("relation.From = %q, want p.Caller", rel.From)
	}
	if rel.Kind != domainmap.RelationKindReferences {
		t.Errorf("relation.Kind = %q, want references", rel.Kind)
	}
}

// ── TestLSPExtractor_WorkspaceError_Propagates ──────────────────────────────

func TestLSPExtractor_WorkspaceError_Propagates(t *testing.T) {
	ext := newTestLSPExtractor(
		nil,
		func(_ context.Context, _, _ string) (lsp.WorkspaceSymbolsResult, error) {
			return lsp.WorkspaceSymbolsResult{}, errors.New("scan failed")
		},
		func(_ context.Context, _ string) (lsp.DocumentSymbolsResult, error) {
			return lsp.DocumentSymbolsResult{}, nil
		},
		func(_ context.Context, _, _ string) (lsp.FindReferencesResult, error) {
			return lsp.FindReferencesResult{}, nil
		},
	)

	_, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: "/bad", WorkspaceID: "ws4"})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

// ── TestLSPExtractor_ContextCancel ──────────────────────────────────────────

func TestLSPExtractor_ContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already cancelled

	ext := newTestLSPExtractor(
		nil,
		func(_ context.Context, _, _ string) (lsp.WorkspaceSymbolsResult, error) {
			return lsp.WorkspaceSymbolsResult{
				Symbols: []lsp.Symbol{{Name: "X", Kind: lsp.SymbolKindFunction, File: "/x/x.go", Line: 1}},
				Count:   1,
			}, nil
		},
		func(_ context.Context, _ string) (lsp.DocumentSymbolsResult, error) {
			return lsp.DocumentSymbolsResult{}, nil
		},
		func(_ context.Context, _, _ string) (lsp.FindReferencesResult, error) {
			return lsp.FindReferencesResult{}, nil
		},
	)

	_, err := ext.Extract(ctx, domainmap.ExtractOptions{Root: "/x", WorkspaceID: "ws5"})
	if err == nil {
		t.Fatal("expected context cancellation error, got nil")
	}
}

// ── fakes ────────────────────────────────────────────────────────────────────

type fakeFallback struct {
	fn func() (domainmap.ExtractResult, error)
}

func (f *fakeFallback) Extract(_ context.Context, _ domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	return f.fn()
}
