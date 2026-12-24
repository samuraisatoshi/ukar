package filemanager

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// sourceCodeExts lists extensions treated as source code for the consultive
// outline mode — languages with a domain-map or LSP symbol extractor.
var sourceCodeExts = map[string]bool{
	".go": true, ".ts": true, ".tsx": true, ".js": true, ".jsx": true,
	".py": true, ".rs": true, ".kt": true, ".java": true,
}

const outlineMinSourceLines = 50

// TryReadSourceOutline attempts consultive-mode outline for a source-code
// file: it lists every symbol declared in the file (name/kind/line) instead
// of a raw paginated dump, preferring the domain map (Tier 1, precise
// EndLine when analyzed) and falling back to a live LSP lookup (Tier 2,
// StartLine only) when Tier 1 has no entries — mirrors SymbolResolver's
// tiering (symbol_resolver.go) but lists ALL symbols instead of resolving
// one by name. ok=false (no error) means: not a recognized source extension,
// file too small, or neither tier returned symbols — the caller must fall
// back to ReadFile in every ok=false case.
func TryReadSourceOutline(absPath, workspaceID string, domainMap DomainMapLookupFn, lspLookup SymbolLookupFn) (FileReadResult, bool, error) {
	if !sourceCodeExts[strings.ToLower(filepath.Ext(absPath))] {
		return FileReadResult{}, false, nil
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return FileReadResult{}, false, nil // let ReadFile produce the real not-found/blocked error
	}
	total := strings.Count(string(data), "\n") + 1
	if total <= outlineMinSourceLines {
		return FileReadResult{}, false, nil
	}

	if domainMap != nil {
		if entities, err := domainMap(workspaceID, absPath); err == nil && len(entities) > 0 {
			outline := make([]OutlineEntry, len(entities))
			for i, e := range entities {
				outline[i] = OutlineEntry{Heading: e.Name + " (" + e.Kind + ")", StartLine: e.StartLine, EndLine: e.EndLine}
			}
			return sourceOutlineResult(absPath, total, outline, "domain map"), true, nil
		}
	}
	if lspLookup != nil {
		if symbols, err := lspLookup(absPath); err == nil && len(symbols) > 0 {
			outline := make([]OutlineEntry, len(symbols))
			for i, s := range symbols {
				outline[i] = OutlineEntry{Heading: s.Name + " (" + s.Kind + ")", StartLine: s.StartLine}
			}
			return sourceOutlineResult(absPath, total, outline, "LSP"), true, nil
		}
	}
	return FileReadResult{}, false, nil
}

func sourceOutlineResult(absPath string, total int, outline []OutlineEntry, source string) FileReadResult {
	return FileReadResult{
		Path:       absPath,
		TotalLines: total,
		IsOutline:  true,
		Outline:    outline,
		Hint:       "arquivo fonte com " + strconv.Itoa(total) + " linhas — outline via " + source + ". Peça uma faixa via offset/limit usando os start_line/end_line acima, ou use lsp_document-symbols/domainmap_query para mais detalhes.",
	}
}

