// tool-depth: compute a shallowness score for every MCP tool handler.
//
// Score = handler_loc / max(1, param_count)
//
// A low score means the handler delegates very little work relative to how
// many parameters it accepts — a candidate for consolidation into a deep module.
//
// Usage:
//
//	go run ./scripts/tool-depth [--root <repo-root>] [--out <report.md>] [--threshold <n>]
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/tabwriter"
)

const defaultThreshold = 5

var (
	reHandleFunc = regexp.MustCompile(`mux\.HandleFunc\("(?:POST|GET|DELETE|PUT|PATCH) (/tools/[^"]+)",\s*h\.(\w+)\)`)
	reReqVar     = regexp.MustCompile(`var req (\w+)`)
	reReqInline  = regexp.MustCompile(`var req struct\s*\{`)
	reStructType = regexp.MustCompile(`^type (\w+) struct\s*\{`)
	reJSONField  = regexp.MustCompile("`[^`]*json:\"[^\"]+\"")
	reFuncDecl   = regexp.MustCompile(`^func \([^)]+\) (\w+)\(w http\.ResponseWriter`)
)

type toolEntry struct {
	Tool       string
	Handler    string
	File       string
	LOC        int
	ParamCount int
	Score      float64
	Note       string
}

func main() {
	root := flag.String("root", ".", "repo root")
	out := flag.String("out", "docs/tool-depth-report.md", "output report path")
	threshold := flag.Float64("threshold", defaultThreshold, "shallow threshold")
	flag.Parse()

	entries, err := analyze(*root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Score != entries[j].Score {
			return entries[i].Score < entries[j].Score
		}
		return entries[i].Tool < entries[j].Tool
	})

	if err := writeReport(entries, *out, *threshold); err != nil {
		fmt.Fprintf(os.Stderr, "error writing report: %v\n", err)
		os.Exit(1)
	}
	printSummary(entries, *threshold)
	fmt.Printf("report written to %s\n", *out)
}

// analyze walks the httpapi tree, collects tool registrations and computes scores.
func analyze(root string) ([]toolEntry, error) {
	httpapiDir := filepath.Join(root, "internal", "infra", "httpapi")

	// Pass 1: collect all Go source files + their content.
	fileContents := map[string][]string{}
	err := filepath.Walk(httpapiDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		lines, readErr := readLines(path)
		if readErr != nil {
			return readErr
		}
		fileContents[path] = lines
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Pass 2: from all files build:
	//   handlerLOC[name] = loc
	//   handlerFile[name] = file
	//   structFields[type] = count
	handlerLOC := map[string]int{}
	handlerFile := map[string]string{}
	structFields := map[string]int{}
	handlerReqType := map[string]string{}

	for path, lines := range fileContents {
		extractHandlers(path, lines, handlerLOC, handlerFile, handlerReqType)
		extractStructFields(lines, structFields)
	}

	// Pass 3: collect registrations.
	var entries []toolEntry
	seen := map[string]bool{}
	for path, lines := range fileContents {
		for _, line := range lines {
			m := reHandleFunc.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			tool, handler := m[1], m[2]
			if seen[tool] {
				continue
			}
			seen[tool] = true

			loc := handlerLOC[handler]
			req := handlerReqType[handler]
			params := structFields[req]
			if params == 0 && req != "" {
				params = 1
			}
			score := float64(loc) / float64(max1(params))
			_ = path

			note := ""
			if req == "" {
				note = "no-req"
			}
			entries = append(entries, toolEntry{
				Tool:       tool,
				Handler:    handler,
				File:       relPath(handlerFile[handler]),
				LOC:        loc,
				ParamCount: params,
				Score:      score,
				Note:       note,
			})
		}
	}
	return entries, nil
}

func extractHandlers(path string, lines []string, locMap map[string]int, fileMap map[string]string, reqMap map[string]string) {
	for i, line := range lines {
		m := reFuncDecl.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		name := m[1]
		fileMap[name] = path
		loc, reqType := extractBody(lines, i)
		locMap[name] = loc
		if reqType != "" {
			reqMap[name] = reqType
		}
	}
}

func extractBody(lines []string, funcLine int) (loc int, reqType string) {
	depth := 0
	started := false
	for i := funcLine; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if !started {
			if strings.Contains(lines[i], "{") {
				depth++
				started = true
			}
			continue
		}
		for _, ch := range l {
			if ch == '{' {
				depth++
			} else if ch == '}' {
				depth--
			}
		}
		if depth == 0 {
			break
		}
		// Count implementation lines (skip blank, pure comment, closing brace).
		if l == "" || strings.HasPrefix(l, "//") || l == "}" || l == "{" {
			continue
		}
		loc++
		// Detect request type.
		if reqType == "" {
			if m := reReqVar.FindStringSubmatch(l); m != nil {
				reqType = m[1]
			} else if reReqInline.MatchString(l) {
				reqType = "__inline__"
			}
		}
	}
	return
}

func extractStructFields(lines []string, structFields map[string]int) {
	inStruct := ""
	depth := 0
	for _, line := range lines {
		l := strings.TrimSpace(line)
		if inStruct == "" {
			m := reStructType.FindStringSubmatch(l)
			if m != nil {
				inStruct = m[1]
				depth = 1
				continue
			}
		} else {
			for _, ch := range l {
				if ch == '{' {
					depth++
				} else if ch == '}' {
					depth--
				}
			}
			if depth == 0 {
				inStruct = ""
				continue
			}
			if reJSONField.MatchString(line) {
				structFields[inStruct]++
			}
		}
	}
}

func writeReport(entries []toolEntry, path string, threshold float64) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := bufio.NewWriter(f)
	fmt.Fprintf(w, "# Tool Depth Report\n\n")
	fmt.Fprintf(w, "**Threshold:** score < %.0f = shallow (candidate for consolidation)  \n", threshold)
	fmt.Fprintf(w, "**Score** = handler LOC / max(1, param count)  \n")
	fmt.Fprintf(w, "**Total tools:** %d\n\n", len(entries))

	shallow := 0
	for _, e := range entries {
		if e.Score < threshold {
			shallow++
		}
	}
	fmt.Fprintf(w, "**Shallow tools (score < %.0f):** %d\n\n", threshold, shallow)

	fmt.Fprintf(w, "## Top 20 Shallowest\n\n")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "| Tool\t| LOC\t| Params\t| Score\t| Note |")
	fmt.Fprintln(tw, "|------\t|----\t|-------\t|------\t|------|")
	limit := 20
	if len(entries) < limit {
		limit = len(entries)
	}
	for _, e := range entries[:limit] {
		fmt.Fprintf(tw, "| %s\t| %d\t| %d\t| %.1f\t| %s |\n",
			e.Tool, e.LOC, e.ParamCount, e.Score, e.Note)
	}
	tw.Flush()

	fmt.Fprintf(w, "\n## Full Table\n\n")
	tw2 := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw2, "| Tool\t| Handler\t| LOC\t| Params\t| Score\t| File |")
	fmt.Fprintln(tw2, "|------\t|-------\t|----\t|-------\t|------\t|------|")
	for _, e := range entries {
		flag := ""
		if e.Score < threshold {
			flag = "⚠"
		}
		fmt.Fprintf(tw2, "| %s %s\t| %s\t| %d\t| %d\t| %.1f\t| %s |\n",
			e.Tool, flag, e.Handler, e.LOC, e.ParamCount, e.Score, e.File)
	}
	tw2.Flush()
	return w.Flush()
}

func printSummary(entries []toolEntry, threshold float64) {
	fmt.Printf("total tools: %d\n", len(entries))
	shallow := 0
	for _, e := range entries {
		if e.Score < threshold {
			shallow++
		}
	}
	fmt.Printf("shallow (score < %.0f): %d\n", threshold, shallow)
	if len(entries) > 0 {
		fmt.Printf("top 5 shallowest:\n")
		limit := 5
		if len(entries) < limit {
			limit = len(entries)
		}
		for _, e := range entries[:limit] {
			fmt.Printf("  %-55s  LOC=%-3d params=%-2d score=%.1f\n",
				e.Tool, e.LOC, e.ParamCount, e.Score)
		}
	}
}

func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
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

func relPath(p string) string {
	parts := strings.SplitN(p, "internal/", 2)
	if len(parts) == 2 {
		return "internal/" + parts[1]
	}
	return p
}

func max1(n int) int {
	if n < 1 {
		return 1
	}
	return n
}
