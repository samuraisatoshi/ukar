package vaulthttp

// Golden tests for the wire contract v1 (CD-UKAR-RECEIPT-REFERENCE-CONTRACT):
// the HTTP default format=full must stay byte-identical to the pre-contract output.

import (
	"bytes"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
)

var updateWireGolden = flag.Bool("update-wire-golden", false, "rewrite testdata/wire_full goldens")

// wireFixture writes the deterministic fixture tree and returns its root.
func wireFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	var notes strings.Builder
	notes.WriteString("# Notes\n")
	for s := 1; s <= 4; s++ {
		fmt.Fprintf(&notes, "\n## Part %d\n", s)
		for i := 1; i <= 24; i++ {
			fmt.Fprintf(&notes, "part %d line %d\n", s, i)
		}
	}
	var code strings.Builder
	code.WriteString("package demo\n")
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&code, "\n// F%d does work %d.\nfunc F%d() int {\n\treturn %d\n}\n", i, i, i, i)
	}
	files := map[string]string{
		"notes.md":  notes.String(),
		"code.go":   code.String(),
		"small.md":  "# Doc\n\n## Sec\nline1\nline2\n\n## Other\nx\n",
		"small.txt": "alpha\nbeta\ngamma\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write fixture %s: %v", name, err)
		}
	}
	return root
}

// wireMux registers the read and write file handlers against root.
func wireMux(t *testing.T, root string) *http.ServeMux {
	t.Helper()
	t.Setenv("FILE_BASE_PATH", root)
	mux := http.NewServeMux()
	NewFileManagerReadHandlers(nil).Register(mux)
	NewFileManagerWriteHandlers(nil).Register(mux)
	return mux
}

// wirePost sends body to route and returns status and raw response bytes.
func wirePost(mux *http.ServeMux, route, body string) (int, []byte) {
	req := httptest.NewRequest(http.MethodPost, route, strings.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w.Code, w.Body.Bytes()
}

// normalizeRoot replaces the temp root (and its symlink-resolved form) with <ROOT>.
func normalizeRoot(b []byte, root string) []byte {
	if real, err := filepath.EvalSymlinks(root); err == nil && real != root {
		b = bytes.ReplaceAll(b, []byte(real), []byte("<ROOT>"))
	}
	return bytes.ReplaceAll(b, []byte(root), []byte("<ROOT>"))
}

var wireFullCases = []struct{ name, route, body string }{
	{"read_range", "/tools/file.read", `{"path":"code.go","offset":2,"limit":5}`},
	{"read_outline_md", "/tools/file.read", `{"path":"notes.md"}`},
	{"read_default_txt", "/tools/file.read", `{"path":"small.txt"}`},
	{"read_missing", "/tools/file.read", `{"path":"nope.txt","offset":1}`},
	{"read_section", "/tools/file.read-section", `{"path":"small.md","heading":"Sec"}`},
	{"search_ctx1", "/tools/file.search", `{"path":"code.go","pattern":"func","context_lines":1}`},
	{"search_default", "/tools/file.search", `{"path":"code.go","pattern":"return"}`},
	{"create", "/tools/file.create", `{"path":"new.txt","type":"raw","sections":{"body":"hello\nworld\n"}}`},
	{"edit_lines", "/tools/file.edit-lines", `{"path":"code.go","start_line":3,"end_line":4,"new_content":"a\nb\nc"}`},
	{"edit_lines_drift", "/tools/file.edit-lines", `{"path":"code.go","start_line":3,"end_line":4,"new_content":"a","expected_first_line":"zzz"}`},
	{"append_section", "/tools/file.append-section", `{"path":"small.md","heading":"Sec","content":"more"}`},
	{"add_heading", "/tools/file.add-heading", `{"path":"small.md","heading":"New","level":2,"content":"body"}`},
	{"write_section", "/tools/file.write-section", `{"path":"small.md","heading":"Other","content":"replaced"}`},
	{"add_bullet", "/tools/file.add-bullet", `{"path":"small.md","bullet":"item","section":"Sec"}`},
	{"delete", "/tools/file.delete", `{"path":"small.txt"}`},
	{"move", "/tools/file.move", `{"from":"small.txt","to":"sub/moved.txt"}`},
}

// TestWireFull_ByteIdenticalToLegacy proves format=full (the HTTP default, sent
// or omitted) returns exactly the bytes captured before the contract existed.
func TestWireFull_ByteIdenticalToLegacy(t *testing.T) {
	for _, tc := range wireFullCases {
		for _, variant := range []string{"omitted", "explicit"} {
			t.Run(tc.name+"/"+variant, func(t *testing.T) {
				root := wireFixture(t)
				mux := wireMux(t, root)
				body := tc.body
				if variant == "explicit" {
					body = `{"format":"full",` + strings.TrimPrefix(body, "{")
				}
				code, raw := wirePost(mux, tc.route, body)
				checkGolden(t, tc.name, variant, code, normalizeRoot(raw, root))
			})
		}
	}
}

// checkGolden writes (update flag, omitted variant) or compares one golden.
func checkGolden(t *testing.T, name, variant string, code int, body []byte) {
	t.Helper()
	got := append([]byte(fmt.Sprintf("status=%d\n", code)), body...)
	golden := filepath.Join("testdata", "wire_full", name+".golden")
	if *updateWireGolden && variant == "omitted" {
		if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
			t.Fatalf("mkdir golden dir: %v", err)
		}
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatalf("write golden %s: %v", golden, err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden %s (run with -update-wire-golden on the legacy code): %v", golden, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("format=full drifted from legacy output\n got: %s\nwant: %s", got, want)
	}
}

// TestWireFull_EditSymbolGolden covers file.edit-symbol with a scripted domain-map
// lookup (no LSP), so its full answer is pinned like the other write tools.
func TestWireFull_EditSymbolGolden(t *testing.T) {
	for _, variant := range []string{"omitted", "explicit"} {
		t.Run(variant, func(t *testing.T) {
			root := wireFixture(t)
			t.Setenv("FILE_BASE_PATH", root)
			mux := http.NewServeMux()
			lookup := func(string, string) ([]filemanager.DomainMapSymbolInfo, error) {
				return []filemanager.DomainMapSymbolInfo{{Name: "F1", Kind: "func", FQN: "demo.F1", StartLine: 4, EndLine: 6}}, nil
			}
			NewFileManagerWriteHandlers(nil).WithDomainMapLookup(lookup).Register(mux)
			body := `{"path":"code.go","symbol":"F1","new_content":"func F1() int {\n\treturn 41\n}"}`
			if variant == "explicit" {
				body = `{"format":"full",` + strings.TrimPrefix(body, "{")
			}
			code, raw := wirePost(mux, "/tools/file.edit-symbol", body)
			checkGolden(t, "edit_symbol", variant, code, normalizeRoot(raw, root))
		})
	}
}
