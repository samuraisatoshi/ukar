// oracle-stale-mark: best-effort, non-blocking bridge between a commit hook
// (out of scope for this program — see internal/app/oraclestale/tracker.go's
// doc comment) and POST /tools/oracle.stale-mark.
//
// Given the list of Go files a commit changed, it extracts every MCP tool
// name registered via `mux.HandleFunc("METHOD /tools/<name>", ...)` in those
// files (the same route-literal convention guidefactory.GroundingCollector
// scans for — see internal/app/guidefactory/grounding.go — reimplemented
// locally here, one regex, to avoid a scripts/ -> internal/app/ dependency)
// and POSTs {tool_names, commit_sha, files} to oracle.stale-mark so
// StatusTracker can flag the guides documenting those tools as needs_review.
//
// No tool names found in any file is a valid, silent no-op (exit 0) — most
// commits don't touch a handler route literal at all. Any other failure
// (unreachable ukar-core, malformed response, ...) is logged to stderr and
// still exits 0: this program must never fail the calling commit hook.
//
// Usage:
//
//	go run -mod=mod ./scripts/oracle-stale-mark --files <a.go,b.go> --commit <sha> [--addr 127.0.0.1:6583]
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// handleFuncToolRE matches the same `HandleFunc("METHOD /tools/<name>", ...)`
// route-literal convention guidefactory.GroundingCollector.collectGo scans
// for, capturing the tool name.
var handleFuncToolRE = regexp.MustCompile(`HandleFunc\(\s*"[A-Z]+ /tools/([a-zA-Z0-9_.\-]+)"`)

// httpTimeout bounds the oracle.stale-mark POST — this program must return
// promptly so it never stalls the calling commit hook.
const httpTimeout = 10 * time.Second

func main() {
	filesFlag := flag.String("files", "", "comma-separated paths of Go files changed by the commit")
	commit := flag.String("commit", "", "commit SHA that changed --files")
	addr := flag.String("addr", envOrDefault("UKAR_ADDR", "127.0.0.1:6583"), "ukar-core address")
	flag.Parse()

	toolNames := extractToolNames(splitNonEmpty(*filesFlag))
	if len(toolNames) == 0 {
		return
	}

	if err := markStale(*addr, toolNames, *commit, splitNonEmpty(*filesFlag)); err != nil {
		fmt.Fprintf(os.Stderr, "oracle-stale-mark: %v\n", err)
	}
}

// extractToolNames reads each path in files and collects every distinct
// tool name matched by handleFuncToolRE across all of them, sorted for
// deterministic output. Unreadable paths (deleted files, permission errors)
// are skipped silently — a best-effort scan, not a strict requirement.
func extractToolNames(files []string) []string {
	seen := make(map[string]bool)
	for _, path := range files {
		content, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, m := range handleFuncToolRE.FindAllStringSubmatch(string(content), -1) {
			seen[m[1]] = true
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// markStale POSTs {tool_names, commit_sha, files} to /tools/oracle.stale-mark.
func markStale(addr string, toolNames []string, commitSHA string, files []string) error {
	port, err := resolveLoopbackAddr(addr)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]any{
		"tool_names": toolNames,
		"commit_sha": commitSHA,
		"files":      files,
	})
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}

	url := fmt.Sprintf("http://127.0.0.1:%d/tools/oracle.stale-mark", port)
	client := &http.Client{Timeout: httpTimeout}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("post oracle.stale-mark: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("oracle.stale-mark returned %d: %s", resp.StatusCode, string(raw))
	}
	return nil
}

// resolveLoopbackAddr parses addr as host:port, enforces a loopback host
// (CWE-918 prevention), and returns the validated port. Mirrors the helper
// in scripts/vault-index so the raw CLI string never reaches the URL
// directly.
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
	if ip == nil || !ip.IsLoopback() {
		return 0, fmt.Errorf("invalid --addr %q: only loopback addresses allowed for security", addr)
	}
	return portNum, nil
}

func splitNonEmpty(csv string) []string {
	if strings.TrimSpace(csv) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(csv, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
