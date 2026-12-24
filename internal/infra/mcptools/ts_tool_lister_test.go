package mcptools

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

const directFixture = `
import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";

export function registerRagOracleTools(server: McpServer): void {
  server.registerTool(
    "rag.oracle-search",
    { description: "x" },
    async () => ({ content: [] }),
  );

  server.registerTool(
    "oracle.reindex",
    { description: "y" },
    async () => ({ content: [] }),
  );
}
`

const wrappedFixture = `
export function registerVaultTools(server: McpServer): void {
  const tool = (
    name: string,
    description: string,
  ): void => {
    server.registerTool(name, { description }, fwd(name));
  };

  tool(
    "vault.read-section",
    "desc",
  );

  tool(
    "vault.write-section",
    "desc",
  );
}
`

func TestTSToolLister_ListToolNames(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "rag_oracle.ts", directFixture)
	writeFixture(t, dir, "vault.ts", wrappedFixture)
	// A .test.ts file must never contribute names (it's test code, not a registry).
	writeFixture(t, dir, "vault.test.ts", `server.registerTool("should.not.appear", {}, async () => ({}));`)

	lister := NewTSToolLister(dir)
	names, err := lister.ListToolNames(context.Background())
	if err != nil {
		t.Fatalf("ListToolNames() error = %v", err)
	}

	want := []string{"oracle.reindex", "rag.oracle-search", "vault.read-section", "vault.write-section"}
	sort.Strings(names)
	if !reflect.DeepEqual(names, want) {
		t.Errorf("ListToolNames() = %v, want %v", names, want)
	}
}

func TestTSToolLister_DedupsAcrossFiles(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "a.ts", `server.registerTool("dup.tool", {}, h);`)
	writeFixture(t, dir, "b.ts", `server.registerTool("dup.tool", {}, h);`)

	names, err := NewTSToolLister(dir).ListToolNames(context.Background())
	if err != nil {
		t.Fatalf("ListToolNames() error = %v", err)
	}
	if len(names) != 1 || names[0] != "dup.tool" {
		t.Errorf("ListToolNames() = %v, want [dup.tool]", names)
	}
}

func TestTSToolLister_MissingDirReturnsError(t *testing.T) {
	lister := NewTSToolLister(filepath.Join(t.TempDir(), "does-not-exist"))
	if _, err := lister.ListToolNames(context.Background()); err == nil {
		t.Fatal("expected error for missing directory, got nil")
	}
}

func TestNewTSToolLister_FallbackResolution(t *testing.T) {
	t.Run("explicit toolsDir wins over everything", func(t *testing.T) {
		t.Setenv("UKAR_MCP_TOOLS_PATH", "/from-env-specific")
		t.Setenv("REPO_ROOT", "/from-repo-root")
		lister := NewTSToolLister("/explicit")
		if lister.toolsDir != "/explicit" {
			t.Fatalf("toolsDir = %q, want /explicit", lister.toolsDir)
		}
	})

	t.Run("UKAR_MCP_TOOLS_PATH wins over REPO_ROOT", func(t *testing.T) {
		t.Setenv("UKAR_MCP_TOOLS_PATH", "/from-env-specific")
		t.Setenv("REPO_ROOT", "/from-repo-root")
		lister := NewTSToolLister("")
		if lister.toolsDir != "/from-env-specific" {
			t.Fatalf("toolsDir = %q, want /from-env-specific", lister.toolsDir)
		}
	})

	t.Run("REPO_ROOT wins over process cwd — regression for the cross-workspace cwd leak", func(t *testing.T) {
		t.Setenv("UKAR_MCP_TOOLS_PATH", "")
		t.Setenv("REPO_ROOT", "/from-repo-root")
		lister := NewTSToolLister("")
		want := filepath.Join("/from-repo-root", "ukar-mcp", "src", "tools")
		if lister.toolsDir != want {
			t.Fatalf("toolsDir = %q, want %q", lister.toolsDir, want)
		}
	})

	t.Run("falls back to process cwd only when nothing else is set", func(t *testing.T) {
		t.Setenv("UKAR_MCP_TOOLS_PATH", "")
		t.Setenv("REPO_ROOT", "")
		wd, err := os.Getwd()
		if err != nil {
			t.Fatalf("os.Getwd: %v", err)
		}
		lister := NewTSToolLister("")
		want := filepath.Join(wd, "ukar-mcp", "src", "tools")
		if lister.toolsDir != want {
			t.Fatalf("toolsDir = %q, want %q", lister.toolsDir, want)
		}
	})
}

func writeFixture(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("write fixture %s: %v", name, err)
	}
}
