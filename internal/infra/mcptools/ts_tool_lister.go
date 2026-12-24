// Package mcptools — ts_tool_lister.go
// TSToolLister implements oracleaudit.ToolNameSource by statically scanning
// the ukar-mcp TypeScript tool registries — the actual server.registerTool(...)
// call sites are the ground truth for what an MCP client's tools/list
// returns (see the ADR note in internal/app/oracleaudit/service.go).
package mcptools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// toolCallRE matches the two registerTool call shapes observed across
// ukar-mcp/src/tools/*.ts:
//
//  1. Direct:  server.registerTool("name.here", ...)
//  2. Wrapped: a local `tool("name.here", ...)` helper defined as
//     `const tool = (name, ...) => { server.registerTool(name, ...) }`
//     and invoked at statement start (see src/tools/vault.ts).
//
// (?m) lets ^ match after each newline so the wrapped-helper call (always
// its own statement) is only matched at line start, not inside identifiers
// like "sometool(".
var toolCallRE = regexp.MustCompile(`(?m)(?:server\.registerTool|^[ \t]*tool)\(\s*["']([a-zA-Z][\w.-]*)["']`)

// TSToolLister scans .ts files under toolsDir for registerTool call sites.
type TSToolLister struct {
	toolsDir string
}

// NewTSToolLister returns a lister targeting toolsDir. If toolsDir is empty,
// it falls back to $UKAR_MCP_TOOLS_PATH or ukar-mcp/src/tools relative to the
// working directory — mirroring oracle.AuditService's guidesDir resolution.
func NewTSToolLister(toolsDir string) *TSToolLister {
	if toolsDir == "" {
		toolsDir = os.Getenv("UKAR_MCP_TOOLS_PATH")
	}
	if toolsDir == "" {
		if root := os.Getenv("REPO_ROOT"); root != "" {
			toolsDir = filepath.Join(root, "ukar-mcp", "src", "tools")
		}
	}
	if toolsDir == "" {
		wd, _ := os.Getwd()
		toolsDir = filepath.Join(wd, "ukar-mcp", "src", "tools")
	}
	return &TSToolLister{toolsDir: toolsDir}
}

// ListToolNames returns the distinct, sorted set of tool names registered
// across every .ts file in toolsDir.
func (l *TSToolLister) ListToolNames(ctx context.Context) ([]string, error) {
	entries, err := os.ReadDir(l.toolsDir)
	if err != nil {
		return nil, fmt.Errorf("mcptools: read tools dir %q: %w", l.toolsDir, err)
	}

	seen := make(map[string]bool)
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".ts") || strings.HasSuffix(e.Name(), ".test.ts") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(l.toolsDir, e.Name()))
		if readErr != nil {
			continue
		}
		for _, m := range toolCallRE.FindAllStringSubmatch(string(data), -1) {
			name := m[1]
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	sort.Strings(names)
	return names, nil
}
