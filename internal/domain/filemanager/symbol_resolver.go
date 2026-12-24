package filemanager

import (
	"fmt"
	"strings"
)

// DomainMapSymbolInfo is a symbol as resolved from the domain map (Tier 1) —
// richer than SymbolInfo: it carries the fully-qualified name (for
// container-based disambiguation) and a real EndLine when the extractor that
// produced it captures block boundaries (CD-DOMAINMAP-ENDLINE).
type DomainMapSymbolInfo struct {
	Name      string
	Kind      string
	FQN       string
	StartLine int
	EndLine   int
}

// DomainMapLookupFn resolves every symbol declared in filePath within
// workspaceID via the domain map (Tier 1 — a Postgres lookup, no subprocess).
// Returns entities with EndLine==0 when the domain map has no precise
// end-of-block data for that entity (file never analyzed, or the language's
// extractor has no reliable notion of "end of block" — today Rust/Dart).
type DomainMapLookupFn func(workspaceID, filePath string) ([]DomainMapSymbolInfo, error)

// ResolvedSymbol is what EditSymbol/ReadSymbol act on: a symbol's precise
// span plus which tier resolved it, so callers never silently get degraded
// precision without a signal.
type ResolvedSymbol struct {
	Name       string
	Kind       string
	StartLine  int
	EndLine    int    // 0 when Resolution == ResolutionLSPFallback (start line only)
	Resolution string // ResolutionDomainMap | ResolutionLSPFallback
}

const (
	// ResolutionDomainMap means Tier 1 (domain map) resolved the symbol with a
	// real EndLine — the caller can safely replace/read the whole body.
	ResolutionDomainMap = "domainmap"
	// ResolutionLSPFallback means Tier 2 (live LSP) resolved the symbol —
	// StartLine only, EndLine is unset. Callers must not assume a body span.
	ResolutionLSPFallback = "lsp-fallback-single-line"
)

// SymbolResolver resolves a named symbol's location in a file, preferring the
// domain map (Tier 1: free, indexed, precise when the entity has EndLine>0)
// and falling back to a live LSP lookup (Tier 2: imprecise, StartLine only)
// when Tier 1 has no usable match — CD-FILE-EDIT-SYMBOL-REWRITE.
type SymbolResolver struct {
	domainMap DomainMapLookupFn // may be nil (Tier 1 disabled — always fall to Tier 2)
	lsp       SymbolLookupFn    // may be nil (Tier 2 disabled — Tier 1 must resolve)
}

// NewSymbolResolver wires both tiers. Either may be nil, but not both — see
// Resolve, which errors if neither tier is configured and needed.
func NewSymbolResolver(domainMap DomainMapLookupFn, lsp SymbolLookupFn) *SymbolResolver {
	return &SymbolResolver{domainMap: domainMap, lsp: lsp}
}

// Resolve finds symbol (optionally filtered by kind and, for disambiguation,
// by container — a substring of the symbol's qualified path, e.g. the
// receiver/class name in "pkg.Type.Method") in filePath.
//
// Tier 1 is tried first. It is skipped in favour of Tier 2 when: no domain-map
// lookup is configured, the lookup errors, no entity matches, or the single
// matching entity has EndLine==0 (file never analyzed, or the language has no
// reliable end-of-block extraction — Rust/Dart today). Tier 1 ambiguity (more
// than one match) is a hard error — it is resolved by supplying container, not
// silently downgraded to Tier 2.
func (sr *SymbolResolver) Resolve(workspaceID, absPath, symbol, kind, container string) (ResolvedSymbol, error) {
	if sr.domainMap != nil {
		entities, err := sr.domainMap(workspaceID, absPath)
		if err == nil {
			matches := filterDomainMapSymbols(entities, symbol, kind, container)
			if len(matches) > 1 {
				return ResolvedSymbol{}, ambiguousDomainMapError(symbol, matches)
			}
			if len(matches) == 1 && matches[0].EndLine > 0 {
				m := matches[0]
				return ResolvedSymbol{
					Name: m.Name, Kind: m.Kind, StartLine: m.StartLine, EndLine: m.EndLine,
					Resolution: ResolutionDomainMap,
				}, nil
			}
		}
	}

	if sr.lsp == nil {
		return ResolvedSymbol{}, fmt.Errorf("symbol %q not found: domain map has no usable entry and no LSP fallback is configured", symbol)
	}
	symbols, err := sr.lsp(absPath)
	if err != nil {
		return ResolvedSymbol{}, fmt.Errorf("symbol lookup failed: %w", err)
	}
	matches := filterSymbolInfos(symbols, symbol, kind)
	if len(matches) == 0 {
		available := make([]string, len(symbols))
		for i, s := range symbols {
			available[i] = fmt.Sprintf("%s (%s)", s.Name, s.Kind)
		}
		return ResolvedSymbol{}, fmt.Errorf("symbol %q not found — available: %s", symbol, strings.Join(available, ", "))
	}
	if len(matches) > 1 {
		return ResolvedSymbol{}, fmt.Errorf("ambiguous: %d symbols match %q — use 'kind' or 'container' to disambiguate", len(matches), symbol)
	}
	m := matches[0]
	return ResolvedSymbol{
		Name: m.Name, Kind: m.Kind, StartLine: m.StartLine,
		Resolution: ResolutionLSPFallback,
	}, nil
}

// filterDomainMapSymbols narrows entities to those named symbol, optionally
// matching kind (case-insensitive substring, mirroring Tier 2's contract) and
// container (substring of FQN's qualifying segment, e.g. "Foo" matches
// "pkg.Foo.Bar" for symbol="Bar").
func filterDomainMapSymbols(entities []DomainMapSymbolInfo, symbol, kind, container string) []DomainMapSymbolInfo {
	var out []DomainMapSymbolInfo
	for _, e := range entities {
		if e.Name != symbol {
			continue
		}
		if kind != "" && !strings.Contains(strings.ToLower(e.Kind), strings.ToLower(kind)) {
			continue
		}
		if container != "" && !strings.Contains(e.FQN, "."+container+".") && !strings.HasPrefix(e.FQN, container+".") {
			continue
		}
		out = append(out, e)
	}
	return out
}

// filterSymbolInfos mirrors EditSymbol's pre-existing Tier 2 matching rule
// (exact name, optional case-insensitive kind substring) unchanged.
func filterSymbolInfos(symbols []SymbolInfo, symbol, kind string) []SymbolInfo {
	var out []SymbolInfo
	for _, s := range symbols {
		if s.Name != symbol {
			continue
		}
		if kind != "" && !strings.Contains(strings.ToLower(s.Kind), strings.ToLower(kind)) {
			continue
		}
		out = append(out, s)
	}
	return out
}

// ambiguousDomainMapError lists each candidate's qualified path and line so
// the caller can retry with a disambiguating container, instead of a bare
// "ambiguous" message.
func ambiguousDomainMapError(symbol string, matches []DomainMapSymbolInfo) error {
	candidates := make([]string, len(matches))
	for i, m := range matches {
		candidates[i] = fmt.Sprintf("%s (line %d)", m.FQN, m.StartLine)
	}
	return fmt.Errorf("ambiguous: %d symbols named %q in the domain map — use 'container' to disambiguate: %s",
		len(matches), symbol, strings.Join(candidates, ", "))
}
