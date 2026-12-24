package filemanager

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// SymbolInfo describes a code symbol located via static analysis.
type SymbolInfo struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	StartLine int    `json:"start_line"`
}

// SymbolLookupFn is the port for resolving symbols in a file.
// Injected at handler construction; keeps filemanager free of LSP imports.
type SymbolLookupFn func(filePath string) ([]SymbolInfo, error)

// FileEditLinesResult holds the outcome of a line-range replacement.
type FileEditLinesResult struct {
	Path        string `json:"path"`
	StartLine   int    `json:"start_line"`
	EndLine     int    `json:"end_line"`
	LinesDelta  int    `json:"lines_delta"`
	DiffPreview string `json:"diff_preview"`
}

// FileEditSymbolResult extends FileEditLinesResult with symbol metadata.
type FileEditSymbolResult struct {
	FileEditLinesResult
	SymbolName string `json:"symbol_name"`
	SymbolKind string `json:"symbol_kind"`
	// Resolution is ResolutionDomainMap or ResolutionLSPFallback — which tier
	// resolved the symbol (CD-FILE-EDIT-SYMBOL-REWRITE). Callers must not
	// assume a full-body replacement happened unless this is ResolutionDomainMap.
	Resolution string `json:"resolution"`
}

// FileWriteSectionResult confirms a section write operation.
type FileWriteSectionResult struct {
	Path    string `json:"path"`
	Created bool   `json:"created"`
}

// EditLines replaces lines [startLine, endLine] (1-indexed, inclusive) with newContent.
// If expectedFirstLine/expectedLastLine are non-empty, validates the current
// content at those positions as an anti-drift guard (expectedLastLine added by
// CD-FILE-EDIT-SYMBOL-REWRITE, same trimmed-string comparison).
func EditLines(absPath string, startLine, endLine int, newContent, expectedFirstLine, expectedLastLine string) (FileEditLinesResult, error) {
	if isBlocked(absPath) {
		return FileEditLinesResult{}, fmt.Errorf("writing '%s' is blocked: sensitive file type", filepath.Base(absPath))
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return FileEditLinesResult{}, fmt.Errorf("file not found: %s", absPath)
	}
	lines := strings.Split(string(data), "\n")
	total := len(lines)

	if startLine < 1 || startLine > total {
		return FileEditLinesResult{}, fmt.Errorf("start_line %d out of range (file has %d lines)", startLine, total)
	}
	if endLine < startLine || endLine > total {
		return FileEditLinesResult{}, fmt.Errorf("end_line %d out of range (start=%d, file has %d lines)", endLine, startLine, total)
	}

	if expectedFirstLine != "" {
		actual := strings.TrimSpace(lines[startLine-1])
		if actual != strings.TrimSpace(expectedFirstLine) {
			return FileEditLinesResult{}, fmt.Errorf(
				"line drift: expected line %d to contain %q but found %q — re-query file.info to get updated line numbers",
				startLine, expectedFirstLine, actual,
			)
		}
	}
	if expectedLastLine != "" {
		actual := strings.TrimSpace(lines[endLine-1])
		if actual != strings.TrimSpace(expectedLastLine) {
			return FileEditLinesResult{}, fmt.Errorf(
				"line drift: expected line %d to contain %q but found %q — re-query file.info to get updated line numbers",
				endLine, expectedLastLine, actual,
			)
		}
	}

	newLines := strings.Split(newContent, "\n")
	before := lines[:startLine-1]
	after := lines[endLine:]
	merged := append(append(append([]string{}, before...), newLines...), after...)
	if err := os.WriteFile(absPath, []byte(strings.Join(merged, "\n")), 0o644); err != nil {
		return FileEditLinesResult{}, fmt.Errorf("write failed: %w", err)
	}

	delta := len(newLines) - (endLine - startLine + 1)
	ctxStart := startLine - 4
	if ctxStart < 0 {
		ctxStart = 0
	}
	var preview strings.Builder
	for i, l := range before[ctxStart:] {
		fmt.Fprintf(&preview, "  %d: %s\n", ctxStart+i+1, l)
	}
	for i, l := range newLines {
		fmt.Fprintf(&preview, "+ %d: %s\n", startLine+i, l)
	}
	newStart := startLine + len(newLines)
	for i, l := range after {
		if i >= 3 {
			break
		}
		fmt.Fprintf(&preview, "  %d: %s\n", newStart+i, l)
	}

	return FileEditLinesResult{
		Path:        absPath,
		StartLine:   startLine,
		EndLine:     endLine,
		LinesDelta:  delta,
		DiffPreview: strings.TrimSuffix(preview.String(), "\n"),
	}, nil
}

// EditSymbol resolves a named symbol via resolver (CD-FILE-EDIT-SYMBOL-REWRITE:
// domain map Tier 1 first — free, indexed, gives a real body span; live LSP
// Tier 2 fallback — StartLine only, same behaviour as before this card), then
// delegates to EditLines using the resolved span.
//
// Before editing, the current line at the resolved StartLine (and EndLine,
// when Tier 1 resolved one) must still contain symbol — this is the cheap
// staleness sanity check: it catches a domain map entry that no longer
// matches the file's real content (e.g. the file changed since the last
// domainmap_analyze) without any extra I/O beyond what EditLines already
// pays, and without requiring a proactive freshness check.
func EditSymbol(absPath, workspaceID, symbol, kind, container, newContent string, resolver *SymbolResolver) (FileEditSymbolResult, error) {
	if resolver == nil {
		return FileEditSymbolResult{}, fmt.Errorf("file.edit-symbol requires a symbol resolver to be configured")
	}
	resolved, err := resolver.Resolve(workspaceID, absPath, symbol, kind, container)
	if err != nil {
		return FileEditSymbolResult{}, err
	}

	endLine := resolved.StartLine
	if resolved.EndLine > 0 {
		endLine = resolved.EndLine
	}

	data, err := os.ReadFile(absPath)
	if err != nil {
		return FileEditSymbolResult{}, fmt.Errorf("file not found: %s", absPath)
	}
	lines := strings.Split(string(data), "\n")
	if resolved.StartLine < 1 || resolved.StartLine > len(lines) {
		return FileEditSymbolResult{}, fmt.Errorf(
			"resolved position for %q (line %d) is stale — file has %d lines; re-run domainmap_analyze",
			symbol, resolved.StartLine, len(lines))
	}
	expectedFirstLine := lines[resolved.StartLine-1]
	if !strings.Contains(expectedFirstLine, symbol) {
		return FileEditSymbolResult{}, fmt.Errorf(
			"resolved position for %q (line %d) looks stale — that line does not contain %q; re-run domainmap_analyze",
			symbol, resolved.StartLine, symbol)
	}
	expectedLastLine := ""
	if endLine >= 1 && endLine <= len(lines) {
		expectedLastLine = lines[endLine-1]
	}

	result, err := EditLines(absPath, resolved.StartLine, endLine, newContent, expectedFirstLine, expectedLastLine)
	if err != nil {
		return FileEditSymbolResult{}, err
	}
	return FileEditSymbolResult{
		FileEditLinesResult: result,
		SymbolName:          resolved.Name,
		SymbolKind:          resolved.Kind,
		Resolution:          resolved.Resolution,
	}, nil
}

// AppendSection appends content under a Markdown heading, creating the section if absent.
func AppendSection(absPath, heading, content string) (FileWriteSectionResult, error) {
	if !strings.HasSuffix(absPath, ".md") {
		return FileWriteSectionResult{}, fmt.Errorf("append-section only supports .md files")
	}
	if isBlocked(absPath) {
		return FileWriteSectionResult{}, fmt.Errorf("writing '%s' is blocked", filepath.Base(absPath))
	}
	raw, err := os.ReadFile(absPath)
	if err != nil && !os.IsNotExist(err) {
		return FileWriteSectionResult{}, fmt.Errorf("append-section: read %s: %w", absPath, err)
	}
	text := string(raw)
	lines := strings.Split(text, "\n")
	target := strings.ToLower(strings.TrimLeft(heading, "# "))
	headingRe := regexp.MustCompile(`^(#{1,6})\s+(.+)`)

	headingLine, headingLevel := -1, 0
	for i, line := range lines {
		m := headingRe.FindStringSubmatch(line)
		if m != nil && strings.ToLower(strings.TrimSpace(m[2])) == target {
			headingLine = i
			headingLevel = len(m[1])
			break
		}
	}

	if headingLine == -1 {
		newText := strings.TrimRight(text, "\n") + "\n\n## " + heading + "\n\n" + strings.TrimRight(content, "\n") + "\n"
		return FileWriteSectionResult{Path: absPath, Created: true}, os.WriteFile(absPath, []byte(newText), 0o644)
	}

	endLine := headingLine + 1
	for endLine < len(lines) {
		m := headingRe.FindStringSubmatch(lines[endLine])
		if m != nil && len(m[1]) <= headingLevel {
			break
		}
		endLine++
	}
	insert := []string{"", strings.TrimRight(content, "\n")}
	newLines := append(append(append([]string{}, lines[:endLine]...), insert...), lines[endLine:]...)
	return FileWriteSectionResult{Path: absPath, Created: false}, os.WriteFile(absPath, []byte(strings.Join(newLines, "\n")), 0o644)
}

// AddHeading appends a new heading (with optional content) at end of a Markdown file.
func AddHeading(absPath, heading string, level int, content string) error {
	if !strings.HasSuffix(absPath, ".md") {
		return fmt.Errorf("add-heading only supports .md files")
	}
	if isBlocked(absPath) {
		return fmt.Errorf("writing '%s' is blocked", filepath.Base(absPath))
	}
	if level < 1 || level > 6 {
		level = 2
	}
	raw, err := os.ReadFile(absPath)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("add-heading: read %s: %w", absPath, err)
	}
	prefix := strings.Repeat("#", level)
	section := fmt.Sprintf("\n%s %s\n", prefix, heading)
	if content != "" {
		section += "\n" + strings.TrimRight(content, "\n") + "\n"
	}
	return os.WriteFile(absPath, []byte(strings.TrimRight(string(raw), "\n")+section), 0o644)
}

// WriteSection replaces the body of a Markdown heading section with new content.
// Creates the section at end of file if not found.
func WriteSection(absPath, heading, content string) (FileWriteSectionResult, error) {
	if !strings.HasSuffix(absPath, ".md") {
		return FileWriteSectionResult{}, fmt.Errorf("write-section only supports .md files")
	}
	if isBlocked(absPath) {
		return FileWriteSectionResult{}, fmt.Errorf("writing '%s' is blocked", filepath.Base(absPath))
	}
	raw, err := os.ReadFile(absPath)
	if err != nil && !os.IsNotExist(err) {
		return FileWriteSectionResult{}, fmt.Errorf("write-section: read %s: %w", absPath, err)
	}
	text := string(raw)
	lines := strings.Split(text, "\n")
	target := strings.ToLower(strings.TrimLeft(heading, "# "))
	headingRe := regexp.MustCompile(`^(#{1,6})\s+(.+)`)

	headingLine, headingLevel := -1, 0
	for i, line := range lines {
		m := headingRe.FindStringSubmatch(line)
		if m != nil && strings.ToLower(strings.TrimSpace(m[2])) == target {
			headingLine = i
			headingLevel = len(m[1])
			break
		}
	}

	if headingLine == -1 {
		newText := strings.TrimRight(text, "\n") + "\n\n## " + heading + "\n\n" + strings.TrimRight(content, "\n") + "\n"
		return FileWriteSectionResult{Path: absPath, Created: true}, os.WriteFile(absPath, []byte(newText), 0o644)
	}

	endLine := headingLine + 1
	for endLine < len(lines) {
		m := headingRe.FindStringSubmatch(lines[endLine])
		if m != nil && len(m[1]) <= headingLevel {
			break
		}
		endLine++
	}
	newLines := append(
		append(append([]string{}, lines[:headingLine+1]...), "", strings.TrimRight(content, "\n"), ""),
		lines[endLine:]...,
	)
	return FileWriteSectionResult{Path: absPath, Created: false}, os.WriteFile(absPath, []byte(strings.Join(newLines, "\n")), 0o644)
}

// AddBullet appends a bullet item to a Markdown file, optionally under a heading section.
func AddBullet(absPath, bullet, section string) error {
	if !strings.HasSuffix(absPath, ".md") {
		return fmt.Errorf("add-bullet only supports .md files")
	}
	if isBlocked(absPath) {
		return fmt.Errorf("writing '%s' is blocked", filepath.Base(absPath))
	}
	if section != "" {
		_, err := AppendSection(absPath, section, "- "+bullet)
		return err
	}
	raw, err := os.ReadFile(absPath)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("add-bullet: read %s: %w", absPath, err)
	}
	newText := strings.TrimRight(string(raw), "\n") + "\n- " + bullet + "\n"
	return os.WriteFile(absPath, []byte(newText), 0o644)
}
