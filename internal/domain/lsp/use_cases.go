package lsp

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// extToLang maps file extensions to LSP language identifiers.
var extToLang = map[string]string{
	".go":    "go",
	".ts":    "typescript",
	".tsx":   "typescript",
	".js":    "javascript",
	".jsx":   "javascript",
	".py":    "python",
	".rs":    "rust",
	".kt":    "kotlin",
	".kts":   "kotlin",
	".dart":  "dart",
	".cs":    "csharp",
	".swift": "swift",
	".java":  "java",
	".c":     "c",
	".h":     "c",
	".cpp":   "cpp",
	".hpp":   "cpp",
	".cc":    "cpp",
	".hh":    "cpp",
	".sh":      "bash",
	".bash":    "bash",
	".tf":      "terraform",
	".tfvars":  "terraform",
	".yaml":    "yaml",
	".yml":     "yaml",
	".json":    "json",
	".toml":    "toml",
}

// languageFromPath returns the LSP language identifier for a file path.
// It checks the basename first (for Dockerfile) then falls back to extension.
func languageFromPath(filePath string) string {
	base := filepath.Base(filePath)
	if base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile.") {
		return "dockerfile"
	}
	return extToLang[strings.ToLower(filepath.Ext(filePath))]
}

// ── public use-cases ─────────────────────────────────────────────────────────

// DocumentSymbols lists top-level symbols defined in filePath.
// Uses the LSP server when available; falls back to regex scanning.
func DocumentSymbols(ctx context.Context, filePath string) (DocumentSymbolsResult, error) {
	lang := languageFromPath(filePath)
	if lang == "" || DefaultRegistry.Probe(lang).Status == ProbeStatusMissing {
		return documentSymbolsRegex(filePath)
	}

	dir := filepath.Dir(filePath)
	session, err := NewWorkspaceSession(ctx, lang, dir)
	if err != nil {
		return documentSymbolsRegex(filePath)
	}
	defer session.Shutdown() //nolint:errcheck

	result, err := session.DocumentSymbols(ctx, filePath)
	if err != nil || result.Count == 0 {
		return documentSymbolsRegex(filePath)
	}
	return result, nil
}

// FindReferences scans filePath for all locations referencing symbol.
// Uses the LSP server when available; falls back to regex scanning.
func FindReferences(ctx context.Context, symbol, filePath string) (FindReferencesResult, error) {
	if strings.TrimSpace(symbol) == "" {
		return FindReferencesResult{}, fmt.Errorf("lsp: symbol is required")
	}

	lang := languageFromPath(filePath)
	if lang == "" || DefaultRegistry.Probe(lang).Status == ProbeStatusMissing {
		return findReferencesRegex(symbol, filePath)
	}

	line, err := findSymbolLine(symbol, filePath)
	if err != nil || line == 0 {
		return findReferencesRegex(symbol, filePath)
	}

	dir := filepath.Dir(filePath)
	session, err := NewWorkspaceSession(ctx, lang, dir)
	if err != nil {
		return findReferencesRegex(symbol, filePath)
	}
	defer session.Shutdown() //nolint:errcheck

	col := findSymbolCol(symbol, filePath, line)
	result, err := session.FindReferences(ctx, filePath, line, col)
	if err != nil {
		return findReferencesRegex(symbol, filePath)
	}
	result.Symbol = symbol
	return result, nil
}

// GotoDefinition locates the declaration of symbol in filePath.
// Uses the LSP server when available; falls back to regex scanning.
func GotoDefinition(ctx context.Context, symbol, filePath string) (GotoDefinitionResult, error) {
	if strings.TrimSpace(symbol) == "" {
		return GotoDefinitionResult{}, fmt.Errorf("lsp: symbol is required")
	}

	lang := languageFromPath(filePath)
	if lang == "" || DefaultRegistry.Probe(lang).Status == ProbeStatusMissing {
		return gotoDefinitionRegex(symbol, filePath)
	}

	line, err := findSymbolLine(symbol, filePath)
	if err != nil || line == 0 {
		return gotoDefinitionRegex(symbol, filePath)
	}

	dir := filepath.Dir(filePath)
	session, err := NewWorkspaceSession(ctx, lang, dir)
	if err != nil {
		return gotoDefinitionRegex(symbol, filePath)
	}
	defer session.Shutdown() //nolint:errcheck

	col := findSymbolCol(symbol, filePath, line)
	result, err := session.GotoDefinition(ctx, filePath, line, col)
	if err != nil || !result.Found {
		return gotoDefinitionRegex(symbol, filePath)
	}
	result.Symbol = symbol
	return result, nil
}

// WorkspaceSymbols scans all source files under workspaceRoot for symbols
// matching query. For each language that has a server available a
// WorkspaceSession is created; remaining languages fall back to regex.
func WorkspaceSymbols(ctx context.Context, query, workspaceRoot string) (WorkspaceSymbolsResult, error) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return WorkspaceSymbolsResult{}, fmt.Errorf("lsp: workspace_root is required")
	}

	// Walk up to 200 files to discover which extensions are present.
	extsSeen := map[string]bool{}
	fileCount := 0
	_ = filepath.WalkDir(workspaceRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if _, ok := extToLang[ext]; ok {
			extsSeen[ext] = true
		}
		fileCount++
		if fileCount >= 200 {
			return filepath.SkipAll
		}
		return nil
	})

	// Deduplicate languages so we only open one session per server.
	langSeen := map[string]bool{}
	for ext := range extsSeen {
		if lang := extToLang[ext]; lang != "" {
			langSeen[lang] = true
		}
	}

	var allSymbols []Symbol
	// coveredExts tracks file extensions whose language had a successful LSP scan.
	coveredExts := make(map[string]bool)

	// LSP pass — one session per available server.
	for lang := range langSeen {
		probe := DefaultRegistry.Probe(lang)
		if probe.Status == ProbeStatusMissing {
			continue
		}
		session, err := NewWorkspaceSession(ctx, lang, workspaceRoot)
		if err != nil {
			continue
		}
		res, err := session.WorkspaceSymbols(ctx, query)
		session.Shutdown() //nolint:errcheck
		if err != nil {
			continue
		}
		allSymbols = append(allSymbols, res.Symbols...)
		if len(res.Symbols) > 0 {
			for ext, l := range extToLang {
				if l == lang {
					coveredExts[ext] = true
				}
			}
		}

	}

	// Regex pass — always covers extensions whose language had no server or errored.
	// When no LSP results at all, covers everything.
	regexRes, regexErr := workspaceSymbolsRegex(query, workspaceRoot)
	if regexErr == nil {
		for _, sym := range regexRes.Symbols {
			ext := strings.ToLower(filepath.Ext(sym.File))
			if !coveredExts[ext] {
				allSymbols = append(allSymbols, sym)
			}
		}
	} else if len(allSymbols) == 0 {
		return WorkspaceSymbolsResult{}, regexErr
	}

	if allSymbols == nil {
		allSymbols = []Symbol{}
	}
	return WorkspaceSymbolsResult{Query: query, Symbols: allSymbols, Count: len(allSymbols)}, nil
}

// ── regex fallbacks ───────────────────────────────────────────────────────────

func documentSymbolsRegex(filePath string) (DocumentSymbolsResult, error) {
	lines, err := readLines(filePath)
	if err != nil {
		return DocumentSymbolsResult{}, fmt.Errorf("lsp: read %q: %w", filePath, err)
	}
	symbols := extractSymbols(filePath, lines)
	return DocumentSymbolsResult{File: filePath, Symbols: symbols, Count: len(symbols)}, nil
}

func findReferencesRegex(symbol, filePath string) (FindReferencesResult, error) {
	lines, err := readLines(filePath)
	if err != nil {
		return FindReferencesResult{}, fmt.Errorf("lsp: read %q: %w", filePath, err)
	}
	var refs []Reference
	for i, line := range lines {
		if strings.Contains(line, symbol) {
			refs = append(refs, Reference{
				File:    filePath,
				Line:    i + 1,
				Context: strings.TrimSpace(line),
			})
		}
	}
	if refs == nil {
		refs = []Reference{}
	}
	return FindReferencesResult{Symbol: symbol, References: refs, Count: len(refs)}, nil
}

func gotoDefinitionRegex(symbol, filePath string) (GotoDefinitionResult, error) {
	lines, err := readLines(filePath)
	if err != nil {
		return GotoDefinitionResult{}, fmt.Errorf("lsp: read %q: %w", filePath, err)
	}
	for i, line := range lines {
		if isDefinitionLine(line, symbol) {
			return GotoDefinitionResult{
				Symbol: symbol,
				Found:  true,
				Definition: &Definition{
					File:    filePath,
					Line:    i + 1,
					Preview: strings.TrimSpace(line),
				},
			}, nil
		}
	}
	return GotoDefinitionResult{Symbol: symbol, Found: false}, nil
}

func workspaceSymbolsRegex(query, workspaceRoot string) (WorkspaceSymbolsResult, error) {
	var allSymbols []Symbol
	err := filepath.WalkDir(workspaceRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !isSourceFile(path) {
			return nil
		}
		lines, err := readLines(path)
		if err != nil {
			return nil
		}
		for _, sym := range extractSymbols(path, lines) {
			if query == "" || strings.Contains(strings.ToLower(sym.Name), strings.ToLower(query)) {
				allSymbols = append(allSymbols, sym)
			}
		}
		if len(allSymbols) >= 200 {
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return WorkspaceSymbolsResult{}, fmt.Errorf("lsp: walk %q: %w", workspaceRoot, err)
	}
	if allSymbols == nil {
		allSymbols = []Symbol{}
	}
	return WorkspaceSymbolsResult{Query: query, Symbols: allSymbols, Count: len(allSymbols)}, nil
}

// ── internal helpers ──────────────────────────────────────────────────────────

// findSymbolLine returns the 1-based line number where symbol appears in
// filePath. It prefers a declaration line (isDefinitionLine); if none is found
// it falls back to the first line that simply contains symbol. Returns 0 when
// the symbol is not found at all.
func findSymbolLine(symbol, filePath string) (int, error) {
	lines, err := readLines(filePath)
	if err != nil {
		return 0, fmt.Errorf("lsp: read %q: %w", filePath, err)
	}
	firstOccurrence := 0
	for i, line := range lines {
		if isDefinitionLine(line, symbol) {
			return i + 1, nil
		}
		if firstOccurrence == 0 && strings.Contains(line, symbol) {
			firstOccurrence = i + 1
		}
	}
	return firstOccurrence, nil
}

// findSymbolCol returns the 0-based character offset of symbol on 1-based lineNum.
func findSymbolCol(symbol, filePath string, lineNum int) int {
	lines, err := readLines(filePath)
	if err != nil || lineNum <= 0 || lineNum > len(lines) {
		return 0
	}
	idx := strings.Index(lines[lineNum-1], symbol)
	if idx < 0 {
		return 0
	}
	return idx
}

var (
	reGoFunc      = regexp.MustCompile(`^func\s+(?:\([^)]+\)\s+)?(\w+)\s*\(`)
	reGoType      = regexp.MustCompile(`^type\s+(\w+)\s+`)
	reGoVar       = regexp.MustCompile(`^var\s+(\w+)`)

	reTSFunction  = regexp.MustCompile(`^(?:export\s+)?(?:async\s+)?function\s+(\w+)`)
	reTSClass     = regexp.MustCompile(`^(?:export\s+)?class\s+(\w+)`)
	reTSInterface = regexp.MustCompile(`^(?:export\s+)?interface\s+(\w+)`)
	reTSConst     = regexp.MustCompile(`^(?:export\s+)?const\s+(\w+)`)
	rePyDef       = regexp.MustCompile(`^def\s+(\w+)`)
	rePyClass     = regexp.MustCompile(`^class\s+(\w+)`)
	reJavaMethod  = regexp.MustCompile(`(?:public|private|protected|static)\s+\w+\s+(\w+)\s*\(`)
	reJavaClass   = regexp.MustCompile(`(?:public|private|abstract)\s+class\s+(\w+)`)

	// infra file regex patterns
	reBashFunc   = regexp.MustCompile(`^(?:function\s+)?(\w+)\s*\(\s*\)`)
	reBashExport = regexp.MustCompile(`^(?:export\s+)?([A-Z_][A-Z0-9_]{2,})\s*=`)
	reTFBlock    = regexp.MustCompile(`^(?:resource|variable|output|data|locals|module)\s+"?(\w[^"]*)"?`)
	reYAMLKey    = regexp.MustCompile(`^([a-zA-Z_][\w-]*)\s*:`)
	reDockerDir  = regexp.MustCompile(`^(FROM|RUN|COPY|ADD|ENV|ARG|ENTRYPOINT|CMD|EXPOSE|WORKDIR|LABEL|USER)\s+(.+)`)
)

func extractSymbols(filePath string, lines []string) []Symbol {
	ext := strings.ToLower(filepath.Ext(filePath))
	var symbols []Symbol
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		sym := matchSymbol(ext, filePath, trimmed, i+1)
		if sym != nil {
			symbols = append(symbols, *sym)
		}
	}
	return symbols
}

func matchSymbol(ext, filePath, line string, lineNum int) *Symbol {
	switch ext {
	case ".go":
		if m := reGoFunc.FindStringSubmatch(line); m != nil {
			kind := SymbolKindFunction
			if strings.Contains(line, ") ") && strings.Index(line, "(") > strings.Index(line, ")") {
				kind = SymbolKindMethod
			}
			return &Symbol{Name: m[1], Kind: kind, File: filePath, Line: lineNum}
		}
		if m := reGoType.FindStringSubmatch(line); m != nil {
			kind := SymbolKindType
			if strings.Contains(line, "struct") {
				kind = SymbolKindStruct
			} else if strings.Contains(line, "interface") {
				kind = SymbolKindInterface
			}
			return &Symbol{Name: m[1], Kind: kind, File: filePath, Line: lineNum}
		}
		if m := reGoVar.FindStringSubmatch(line); m != nil {
			return &Symbol{Name: m[1], Kind: SymbolKindVar, File: filePath, Line: lineNum}
		}
	case ".ts", ".tsx", ".js", ".jsx":
		if m := reTSFunction.FindStringSubmatch(line); m != nil {
			return &Symbol{Name: m[1], Kind: SymbolKindFunction, File: filePath, Line: lineNum}
		}
		if m := reTSClass.FindStringSubmatch(line); m != nil {
			return &Symbol{Name: m[1], Kind: SymbolKindClass, File: filePath, Line: lineNum}
		}
		if m := reTSInterface.FindStringSubmatch(line); m != nil {
			return &Symbol{Name: m[1], Kind: SymbolKindInterface, File: filePath, Line: lineNum}
		}
		if m := reTSConst.FindStringSubmatch(line); m != nil {
			return &Symbol{Name: m[1], Kind: SymbolKindConst, File: filePath, Line: lineNum}
		}
	case ".py":
		if m := rePyDef.FindStringSubmatch(line); m != nil {
			return &Symbol{Name: m[1], Kind: SymbolKindFunction, File: filePath, Line: lineNum}
		}
		if m := rePyClass.FindStringSubmatch(line); m != nil {
			return &Symbol{Name: m[1], Kind: SymbolKindClass, File: filePath, Line: lineNum}
		}
	case ".java":
		if m := reJavaClass.FindStringSubmatch(line); m != nil {
			return &Symbol{Name: m[1], Kind: SymbolKindClass, File: filePath, Line: lineNum}
		}
		if m := reJavaMethod.FindStringSubmatch(line); m != nil {
			return &Symbol{Name: m[1], Kind: SymbolKindMethod, File: filePath, Line: lineNum}
		}
	case ".sh", ".bash":
		if m := reBashFunc.FindStringSubmatch(line); m != nil && m[1] != "" {
			return &Symbol{Name: m[1], Kind: SymbolKindFunction, File: filePath, Line: lineNum}
		}
		if m := reBashExport.FindStringSubmatch(line); m != nil {
			return &Symbol{Name: m[1], Kind: SymbolKindVar, File: filePath, Line: lineNum}
		}
	case ".tf", ".tfvars":
		if m := reTFBlock.FindStringSubmatch(line); m != nil {
			name := strings.Trim(m[1], `" `)
			return &Symbol{Name: name, Kind: SymbolKindVar, File: filePath, Line: lineNum}
		}
	case ".yaml", ".yml":
		if m := reYAMLKey.FindStringSubmatch(line); m != nil {
			return &Symbol{Name: m[1], Kind: SymbolKindVar, File: filePath, Line: lineNum}
		}
	case "": // Dockerfile (no extension)
		base := filepath.Base(filePath)
		if base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile.") {
			if m := reDockerDir.FindStringSubmatch(line); m != nil {
				name := strings.Fields(m[2])[0]
				return &Symbol{Name: m[1] + ":" + name, Kind: SymbolKindConst, File: filePath, Line: lineNum}
			}
		}
	}
	return nil
}

// isDefinitionLine returns true when line looks like a declaration of symbol.
func isDefinitionLine(line, symbol string) bool {
	patterns := []string{
		"func " + symbol + "(",
		"func (",
		"type " + symbol + " ",
		"class " + symbol,
		"interface " + symbol,
		"function " + symbol,
		"const " + symbol + " ",
		"var " + symbol + " ",
		"def " + symbol + "(",
	}
	for _, p := range patterns {
		if strings.Contains(line, p) && strings.Contains(line, symbol) {
			return true
		}
	}
	return false
}

func isSourceFile(path string) bool {
	base := filepath.Base(path)
	if base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile.") {
		return true
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".java",
		".sh", ".bash", ".tf", ".tfvars", ".yaml", ".yml", ".json", ".toml":
		return true
	}
	return false
}

func readLines(filePath string) ([]string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	return lines, sc.Err()
}


