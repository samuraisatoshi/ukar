// entropy-scan: detect codebase entropy signals and auto-create sidetasks.
//
// Signals:
//   1. TODO/FIXME/HACK comments in *.go and *.ts (excluding vendor/, node_modules/, dist/)
//   2. MCP tools with no test/cmd caller (registered in httpapi but not referenced elsewhere)
//
// For each finding a sidetask is created via POST /tools/sidetask-create on the
// local ukar-core instance. A summary report is written to docs/entropy-report.md.
//
// Usage:
//
//	go run -mod=mod ./scripts/entropy-scan [--root <repo-root>] [--out <report.md>] [--addr <ukar-core>] [--dry-run]
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	reTodoComment  = regexp.MustCompile(`(?i)//\s*(TODO|FIXME|HACK)[:\s](.+)`)
	reHandleFunc   = regexp.MustCompile(`mux\.HandleFunc\("(?:POST|GET|DELETE|PUT|PATCH) (/tools/[^"]+)"`)
	skipDirs       = map[string]bool{"vendor": true, "node_modules": true, "dist": true, ".git": true, ".ukar": true}
)

type finding struct {
	Kind    string // "todo" | "tool-no-caller"
	File    string
	Line    int
	Detail  string
	Tool    string
}

func main() {
	root    := flag.String("root", ".", "repo root")
	out     := flag.String("out", "docs/entropy-report.md", "output report path")
	addr    := flag.String("addr", envOrDefault("UKAR_ADDR", "127.0.0.1:6583"), "ukar-core address")
	dryRun  := flag.Bool("dry-run", false, "skip sidetask creation")
	flag.Parse()

	port, err := resolveLoopbackAddr(*addr)
	if err != nil {
		fatalf("%v", err)
	}

	fmt.Println("entropy-scan starting...")

	todos, err := scanTodos(*root)
	if err != nil {
		fatalf("scan todos: %v", err)
	}
	fmt.Printf("  todos/fixme/hack: %d\n", len(todos))

	noCallerTools, err := scanToolsWithoutCallers(*root)
	if err != nil {
		fatalf("scan tools: %v", err)
	}
	fmt.Printf("  tools without callers: %d\n", len(noCallerTools))

	all := append(todos, noCallerTools...)

	created := 0
	if !*dryRun && len(all) > 0 {
		fmt.Printf("creating %d sidetasks via 127.0.0.1:%d...\n", len(all), port)
		for _, f := range all {
			if err := createSidetask(port, f); err != nil {
				fmt.Fprintf(os.Stderr, "  warn: sidetask failed for %s: %v\n", f.Detail, err)
			} else {
				created++
			}
		}
		fmt.Printf("  created: %d\n", created)
	}

	if err := writeReport(all, *out, *dryRun); err != nil {
		fatalf("write report: %v", err)
	}
	fmt.Printf("report written to %s\n", *out)
}

// scanTodos walks *.go and *.ts files and collects TODO/FIXME/HACK comments.
func scanTodos(root string) ([]finding, error) {
	var findings []finding
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			if skipDirs[info.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(path)
		if ext != ".go" && ext != ".ts" {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		lineNum := 0
		for sc.Scan() {
			lineNum++
			line := sc.Text()
			if m := reTodoComment.FindStringSubmatch(line); m != nil {
				findings = append(findings, finding{
					Kind:   "todo",
					File:   relPath(root, path),
					Line:   lineNum,
					Detail: fmt.Sprintf("%s: %s", strings.ToUpper(m[1]), strings.TrimSpace(m[2])),
				})
			}
		}
		return nil
	})
	return findings, err
}

// scanToolsWithoutCallers finds MCP tools registered in httpapi that have no
// reference in any *_test.go or cmd/ file.
func scanToolsWithoutCallers(root string) ([]finding, error) {
	httpapiDir := filepath.Join(root, "internal", "infra", "httpapi")

	// Collect all registered tool paths.
	tools := map[string]string{} // tool_path → file
	err := filepath.Walk(httpapiDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		lines, _ := readLines(path)
		for _, line := range lines {
			if m := reHandleFunc.FindStringSubmatch(line); m != nil {
				tools[m[1]] = relPath(root, path)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Build caller set from test files and cmd/.
	callerDirs := []string{
		filepath.Join(root, "internal", "infra", "httpapi"),
		filepath.Join(root, "cmd"),
		filepath.Join(root, "ukar-mcp"),
	}
	callers := map[string]bool{}
	for _, dir := range callerDirs {
		filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return err
			}
			if skipDirs[filepath.Base(filepath.Dir(path))] {
				return nil
			}
			lines, _ := readLines(path)
			for _, line := range lines {
				for tool := range tools {
					// Match the tool name (last segment e.g. "kanban.card-move")
					toolName := tool[len("/tools/"):]
					if strings.Contains(line, toolName) {
						callers[tool] = true
					}
				}
			}
			return nil
		})
	}

	var findings []finding
	sortedTools := make([]string, 0, len(tools))
	for t := range tools {
		sortedTools = append(sortedTools, t)
	}
	sort.Strings(sortedTools)

	for _, tool := range sortedTools {
		if !callers[tool] {
			findings = append(findings, finding{
				Kind:   "tool-no-caller",
				File:   tools[tool],
				Detail: "no test/cmd caller found",
				Tool:   tool,
			})
		}
	}
	return findings, nil
}

type sidetaskCreateReq struct {
	Title           string `json:"title"`
	Category        string `json:"category"`
	Reason          string `json:"reason"`
	Decision        string `json:"decision"`
	Action          string `json:"action"`
	ExpectedOutcome string `json:"expected_outcome"`
}

func createSidetask(port int, f finding) error {
	var title, reason, action string
	switch f.Kind {
	case "todo":
		// Prefix with "entropy:" to avoid IsProductDeliverable triggers.
		title = fmt.Sprintf("entropy: %s", truncate(f.Detail, 60))
		reason = fmt.Sprintf("entropy scan found comment at %s:%d", f.File, f.Line)
		action = fmt.Sprintf("review and address comment at %s line %d", f.File, f.Line)
	case "tool-no-caller":
		title = fmt.Sprintf("entropy: no-caller tool %s", truncate(f.Tool, 50))
		reason = fmt.Sprintf("tool %s registered in %s has no test or cmd caller", f.Tool, f.File)
		action = fmt.Sprintf("verify if tool %s is still needed; add test or remove registration", f.Tool)
	}

	body, _ := json.Marshal(sidetaskCreateReq{
		Title:           title,
		Category:        "operational",
		Reason:          reason,
		Decision:        "track as entropy finding and address in next cleanup sprint",
		Action:          action,
		ExpectedOutcome: "finding resolved or promoted to kanban card",
	})

	// URL is assembled from a hardcoded loopback literal and a validated integer
	// port — the raw CLI string never reaches http.NewRequest (CWE-918).
	url := "http://127.0.0.1:" + strconv.Itoa(port) + "/tools/sidetask-create"
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ukar-Workspace", envOrDefault("UKAR_WORKSPACE", "UKAR"))
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

func writeReport(findings []finding, path string, dryRun bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := bufio.NewWriter(f)
	now := time.Now().Format("2006-01-02")
	fmt.Fprintf(w, "# Entropy Report — %s\n\n", now)
	if dryRun {
		fmt.Fprintf(w, "> **dry-run** — sidetasks not created\n\n")
	}

	todos := filterKind(findings, "todo")
	noCallers := filterKind(findings, "tool-no-caller")

	fmt.Fprintf(w, "## Summary\n\n")
	fmt.Fprintf(w, "| Signal | Count |\n|--------|-------|\n")
	fmt.Fprintf(w, "| TODO/FIXME/HACK | %d |\n", len(todos))
	fmt.Fprintf(w, "| Tools without callers | %d |\n\n", len(noCallers))

	if len(todos) > 0 {
		fmt.Fprintf(w, "## TODO / FIXME / HACK (%d)\n\n", len(todos))
		fmt.Fprintf(w, "| File | Line | Detail |\n|------|------|--------|\n")
		for _, t := range todos {
			fmt.Fprintf(w, "| %s | %d | %s |\n", t.File, t.Line, t.Detail)
		}
		fmt.Fprintln(w)
	}

	if len(noCallers) > 0 {
		fmt.Fprintf(w, "## Tools Without Callers (%d)\n\n", len(noCallers))
		fmt.Fprintf(w, "| Tool | Registered In |\n|------|---------------|\n")
		for _, t := range noCallers {
			fmt.Fprintf(w, "| %s | %s |\n", t.Tool, t.File)
		}
		fmt.Fprintln(w)
	}
	return w.Flush()
}

func filterKind(findings []finding, kind string) []finding {
	var out []finding
	for _, f := range findings {
		if f.Kind == kind {
			out = append(out, f)
		}
	}
	return out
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

func relPath(root, path string) string {
	r, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return r
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// resolveLoopbackAddr parses addr as host:port, enforces that the host is a
// loopback address or "localhost" (CWE-918 prevention), and returns only the
// validated port integer. Callers construct the HTTP URL from a hardcoded
// loopback literal ("127.0.0.1") plus this integer — so the raw CLI string
// never flows into http.NewRequest.
func resolveLoopbackAddr(addr string) (int, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, fmt.Errorf("invalid --addr %q: must be host:port (e.g. 127.0.0.1:6583)", addr)
	}
	portNum, err := strconv.Atoi(port)
	if err != nil {
		return 0, fmt.Errorf("invalid --addr %q: port must be numeric", addr)
	}
	if host == "localhost" {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return 0, fmt.Errorf("invalid --addr %q: only loopback addresses or localhost allowed for security", addr)
	}
	if !ip.IsLoopback() {
		return 0, fmt.Errorf("invalid --addr %q: only loopback addresses allowed for security (127.x.x.x, ::1)", addr)
	}
	return portNum, nil
}

// validateAddr is kept for backward-compatibility with tests; it delegates to
// resolveLoopbackAddr and discards the resolved address.
func validateAddr(addr string) error {
	_, err := resolveLoopbackAddr(addr)
	return err
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", args...)
	os.Exit(1)
}
