package vaulthttp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
)

// outlineLookup stands in for the domain map: it knows the functions of the fixture.
func outlineLookup(_, _ string) ([]filemanager.DomainMapSymbolInfo, error) {
	return []filemanager.DomainMapSymbolInfo{{Name: "F1", Kind: "func", StartLine: 2, EndLine: 4}}, nil
}

// outlineMux serves file.read over a root that holds one Go file longer than the outline threshold.
func outlineMux(t *testing.T) (*http.ServeMux, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("FILE_BASE_PATH", root)
	var src strings.Builder
	src.WriteString("package demo\n")
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&src, "\nfunc F%d() int {\n\treturn %d\n}\n", i, i)
	}
	abs := filepath.Join(root, "big.go")
	if err := os.WriteFile(abs, []byte(src.String()), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	mux := http.NewServeMux()
	NewFileManagerReadHandlers(nil).WithDomainMapLookup(outlineLookup).Register(mux)
	return mux, abs
}

func readBody(t *testing.T, fields map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}

// The brief read of a source file with no range keeps the consultive outline of the full read.
func TestBriefRead_NoRangeKeepsSourceOutline(t *testing.T) {
	mux, abs := outlineMux(t)
	fullCode, full := wirePost(mux, "/tools/file.read", readBody(t, map[string]any{"path": abs}))
	briefCode, brief := wirePost(mux, "/tools/file.read", readBody(t, map[string]any{"path": abs, "format": "brief"}))
	if fullCode != http.StatusOK || briefCode != http.StatusOK {
		t.Fatalf("status full %d brief %d", fullCode, briefCode)
	}
	if !bytes.Contains(full, []byte(`"is_outline":true`)) {
		t.Fatalf("the full read is not an outline, the fixture is wrong: %s", full)
	}
	if !bytes.Equal(full, brief) {
		t.Fatalf("brief read differs from the full outline\nfull:  %s\nbrief: %s", full, brief)
	}
}

// A range still gives plain lines with the hash, and if_hash still answers unchanged.
func TestBriefRead_RangeStillGivesLinesAndHash(t *testing.T) {
	mux, abs := outlineMux(t)
	code, out, m := callJSON(t, mux, "/tools/file.read", map[string]any{"path": abs, "format": "brief", "offset": 1, "limit": 5})
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, out)
	}
	if _, outline := m["is_outline"]; outline {
		t.Fatalf("a range must not give the outline: %s", out)
	}
	hash, _ := m["hash"].(string)
	if hash == "" || !strings.Contains(out, "package demo") {
		t.Fatalf("brief range has no hash or no lines: %s", out)
	}
	_, same, sm := callJSON(t, mux, "/tools/file.read", map[string]any{"path": abs, "format": "brief", "if_hash": hash})
	if sm["unchanged"] != true {
		t.Fatalf("if_hash of an unchanged file must answer unchanged: %s", same)
	}
}

// A small source file has no outline, so the brief read still gives its lines.
func TestBriefRead_SmallSourceFileGivesLines(t *testing.T) {
	root := wireFixture(t)
	mux := http.NewServeMux()
	t.Setenv("FILE_BASE_PATH", root)
	NewFileManagerReadHandlers(nil).WithDomainMapLookup(outlineLookup).Register(mux)
	_, out, m := callJSON(t, mux, "/tools/file.read", map[string]any{"path": filepath.Join(root, "code.go"), "format": "brief"})
	if _, outline := m["is_outline"]; outline || m["hash"] == nil {
		t.Fatalf("a small file must give the lines brief: %s", out)
	}
}
