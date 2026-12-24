package guidefactory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repoRoot resolves the repository root from this test's package directory
// (internal/app/guidefactory), so tests exercise the real, committed
// internal/infra/httpapi and ukar-mcp/src/tools trees — not fixtures.
func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	root, err := filepath.Abs(filepath.Join(wd, "..", "..", ".."))
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	return root
}

func newTestCollector(t *testing.T) (*GroundingCollector, string, string) {
	t.Helper()
	root := repoRoot(t)
	goRoot := filepath.Join(root, "internal", "infra", "httpapi")
	tsRoot := filepath.Join(root, "ukar-mcp", "src", "tools")
	return NewGroundingCollector(goRoot, tsRoot), goRoot, tsRoot
}

func TestCollect_RealTools_FindBothSides(t *testing.T) {
	collector, goRoot, tsRoot := newTestCollector(t)

	cases := []struct {
		toolName   string
		wantGoFile string
		wantTSFile string
	}{
		{
			toolName:   "oracle.consult",
			wantGoFile: filepath.Join(goRoot, "oracle_consult.go"),
			wantTSFile: filepath.Join(tsRoot, "rag_oracle.ts"),
		},
		{
			toolName:   "tool-advisor",
			wantGoFile: filepath.Join(goRoot, "tool_advisor.go"),
			wantTSFile: filepath.Join(tsRoot, "tool_advisor.ts"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.toolName, func(t *testing.T) {
			bundle, err := collector.Collect(context.Background(), tc.toolName)
			if err != nil {
				t.Fatalf("Collect(%q): %v", tc.toolName, err)
			}
			if !bundle.Found {
				t.Fatalf("Collect(%q): Found = false, want true", tc.toolName)
			}
			if bundle.ToolName != tc.toolName {
				t.Errorf("ToolName = %q, want %q", bundle.ToolName, tc.toolName)
			}
			if bundle.GoFile != tc.wantGoFile {
				t.Errorf("GoFile = %q, want %q", bundle.GoFile, tc.wantGoFile)
			}
			if bundle.TSFile != tc.wantTSFile {
				t.Errorf("TSFile = %q, want %q", bundle.TSFile, tc.wantTSFile)
			}
			if !strings.Contains(bundle.GoSource, "/tools/"+tc.toolName) {
				t.Errorf("GoSource missing route literal for %q:\n%s", tc.toolName, bundle.GoSource)
			}
			if !strings.Contains(bundle.TSSource, `"`+tc.toolName+`"`) {
				t.Errorf("TSSource missing registerTool literal for %q:\n%s", tc.toolName, bundle.TSSource)
			}
			if !strings.Contains(bundle.TSSource, "registerTool") {
				t.Errorf("TSSource missing registerTool call for %q:\n%s", tc.toolName, bundle.TSSource)
			}
		})
	}
}

func TestCollect_UnknownTool_NotFoundWithoutError(t *testing.T) {
	collector, _, _ := newTestCollector(t)

	bundle, err := collector.Collect(context.Background(), "this.tool.does-not-exist-xyz")
	if err != nil {
		t.Fatalf("Collect: unexpected error: %v", err)
	}
	if bundle.Found {
		t.Fatalf("Found = true, want false: %+v", bundle)
	}
	if bundle.GoFile != "" || bundle.GoSource != "" {
		t.Errorf("expected empty Go fields, got GoFile=%q GoSource=%q", bundle.GoFile, bundle.GoSource)
	}
	if bundle.TSFile != "" || bundle.TSSource != "" {
		t.Errorf("expected empty TS fields, got TSFile=%q TSSource=%q", bundle.TSFile, bundle.TSSource)
	}
}

func TestCollect_MissingRoot_ReturnsError(t *testing.T) {
	c := NewGroundingCollector("/no/such/dir/at/all", "/no/such/dir/either")
	_, err := c.Collect(context.Background(), "oracle.consult")
	if err == nil {
		t.Fatal("expected error for missing goRoot, got nil")
	}
}

func TestMatchingParenEnd_NestedCalls(t *testing.T) {
	s := `foo(bar(1, 2), baz(3))rest`
	end := matchingParenEnd(s, strings.IndexByte(s, '('))
	if end < 0 {
		t.Fatalf("matchingParenEnd: no match found")
	}
	got := s[:end]
	want := `foo(bar(1, 2), baz(3))`
	if got != want {
		t.Errorf("matchingParenEnd: got %q, want %q", got, want)
	}
}
