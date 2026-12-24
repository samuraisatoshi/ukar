// Package guidefactory — grounding.go
// GroundingCollector is the first stage of the Oracle guide-draft pipeline
// (EP-106 Wave 3, GF-T01): given a canonical MCP tool name (as it appears in
// oracleaudit.Report.ToolsSemGuide), it locates the REAL code that
// implements that tool — the Go HTTP handler that registers its route and
// the TypeScript registerTool call site that exposes it to MCP clients —
// and returns both as a GroundingBundle.
//
// This exists so the next pipeline stage (LLM guide-draft generation) is
// ANCHORED to real code instead of the model's memory: two prior incidents
// in this project showed a fabricated guide is worse than no guide at all.
// A tool with no locatable Go or TS source (Found:false) is a valid result,
// not an error — the draft stage decides whether to skip it or record it as
// "sem grounding disponível".
package guidefactory

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// GroundingBundle is the code evidence collected for one MCP tool. GoFile
// and TSFile carry the exact paths read, so the draft stage can cite them as
// proof of provenance and a human reviewer can verify them later.
type GroundingBundle struct {
	ToolName string
	GoSource string
	GoFile   string
	TSSource string
	TSFile   string
	Found    bool
}

// GroundingCollector locates the Go HTTP handler and TypeScript registerTool
// call site backing an MCP tool name.
type GroundingCollector struct {
	goRoot string
	tsRoot string
}

// NewGroundingCollector wires a collector that scans goRoot recursively for
// the `mux.HandleFunc("METHOD /tools/<name>", ...)` route literal (e.g.
// internal/infra/httpapi, which fans out into agents/, kanban/, oracle/,
// rag/, vault/ and other subpackages) and tsRoot for the matching
// `server.registerTool("<name>", ...)` call site (e.g. ukar-mcp/src/tools).
func NewGroundingCollector(goRoot, tsRoot string) *GroundingCollector {
	return &GroundingCollector{goRoot: goRoot, tsRoot: tsRoot}
}

// maxWholeFileLines is the size under which the whole Go source file is used
// as grounding verbatim; above it, only the enclosing handler function (plus
// any struct types it references) is extracted, to keep the LLM prompt lean.
const maxWholeFileLines = 400

// Collect finds the grounding for toolName. Found is false — with no error —
// when neither the Go route nor the TS registration is located; a missing
// goRoot/tsRoot directory, by contrast, is a real error (misconfiguration).
func (c *GroundingCollector) Collect(ctx context.Context, toolName string) (GroundingBundle, error) {
	bundle := GroundingBundle{ToolName: toolName}

	goFile, goSrc, err := c.collectGo(ctx, toolName)
	if err != nil {
		return GroundingBundle{}, fmt.Errorf("guidefactory: collect go source for %q: %w", toolName, err)
	}
	bundle.GoFile, bundle.GoSource = goFile, goSrc

	tsFile, tsSrc, err := c.collectTS(ctx, toolName)
	if err != nil {
		return GroundingBundle{}, fmt.Errorf("guidefactory: collect ts source for %q: %w", toolName, err)
	}
	bundle.TSFile, bundle.TSSource = tsFile, tsSrc

	bundle.Found = bundle.GoFile != "" || bundle.TSFile != ""
	return bundle, nil
}

func (c *GroundingCollector) collectGo(ctx context.Context, toolName string) (string, string, error) {
	re := regexp.MustCompile(`HandleFunc\(\s*"[A-Z]+ /tools/` + regexp.QuoteMeta(toolName) + `"`)

	path, content, err := findFirstMatch(ctx, c.goRoot, ".go", "_test.go", re)
	if err != nil || path == "" {
		return "", "", err
	}
	return path, extractGoSnippet(content, re), nil
}

func (c *GroundingCollector) collectTS(ctx context.Context, toolName string) (string, string, error) {
	re := regexp.MustCompile(`(?m)(?:server\.registerTool|^[ \t]*tool)\(\s*["']` + regexp.QuoteMeta(toolName) + `["']`)

	path, content, err := findFirstMatch(ctx, c.tsRoot, ".ts", ".test.ts", re)
	if err != nil || path == "" {
		return "", "", err
	}
	return path, extractTSSnippet(content, re), nil
}

// findFirstMatch walks root (files ending in ext, excluding excludeSuffix)
// and returns the path and content of the first file whose bytes match re.
// No match is ("", "", nil) — a valid "not found" outcome, not an error.
func findFirstMatch(ctx context.Context, root, ext, excludeSuffix string, re *regexp.Regexp) (string, string, error) {
	var foundPath string
	var content []byte

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ext) || strings.HasSuffix(name, excludeSuffix) {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		if re.Match(data) {
			foundPath = path
			content = data
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", "", err
	}
	if foundPath == "" {
		return "", "", nil
	}
	return foundPath, string(content), nil
}

var (
	funcStartRE  = regexp.MustCompile(`(?m)^func\b`)
	typeStructRE = regexp.MustCompile(`(?ms)^type\s+(\w+)\s+struct\s*\{.*?\n\}\n`)
)

// extractGoSnippet returns the whole file when small, or the enclosing
// handler function (found via brace matching) plus any struct type
// declarations in the file that the function body references.
func extractGoSnippet(content string, matchRE *regexp.Regexp) string {
	if strings.Count(content, "\n") <= maxWholeFileLines {
		return content
	}

	loc := matchRE.FindStringIndex(content)
	if loc == nil {
		return content
	}
	fnStart := lastMatchBefore(funcStartRE, content, loc[0])
	if fnStart < 0 {
		return content
	}
	fnEnd := matchingBraceEnd(content, fnStart)
	if fnEnd <= fnStart {
		return content
	}
	fnBody := content[fnStart:fnEnd]

	var sb strings.Builder
	for _, m := range typeStructRE.FindAllStringSubmatch(content, -1) {
		if strings.Contains(fnBody, m[1]) {
			sb.WriteString(m[0])
			sb.WriteString("\n")
		}
	}
	sb.WriteString(fnBody)
	return sb.String()
}

// extractTSSnippet returns the full `server.registerTool(...)` /
// `tool(...)` call statement (schema, description and handler included) via
// paren matching from the call site located by matchRE.
func extractTSSnippet(content string, matchRE *regexp.Regexp) string {
	loc := matchRE.FindStringIndex(content)
	if loc == nil {
		return content
	}
	matched := content[loc[0]:loc[1]]
	parenRel := strings.IndexByte(matched, '(')
	if parenRel < 0 {
		return content
	}
	parenAbs := loc[0] + parenRel
	end := matchingParenEnd(content, parenAbs)
	if end < 0 {
		return content
	}
	if end < len(content) && content[end] == ';' {
		end++
	}
	return strings.TrimLeft(content[loc[0]:end], " \t")
}

func lastMatchBefore(re *regexp.Regexp, s string, pos int) int {
	matches := re.FindAllStringIndex(s[:pos], -1)
	if len(matches) == 0 {
		return -1
	}
	return matches[len(matches)-1][0]
}

// matchingBraceEnd counts braces naively (no string-literal awareness); a
// source literal containing an unbalanced '{' or '}' would shift the match.
// Not observed in any tool handler in this repo as of GF-T01.
func matchingBraceEnd(s string, from int) int {
	open := strings.IndexByte(s[from:], '{')
	if open < 0 {
		return -1
	}
	open += from
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

func matchingParenEnd(s string, openIdx int) int {
	if openIdx >= len(s) || s[openIdx] != '(' {
		return -1
	}
	depth := 0
	for i := openIdx; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}
