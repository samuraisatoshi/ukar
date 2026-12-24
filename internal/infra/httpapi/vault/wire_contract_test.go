package vaulthttp

// Contract tests for the wire contract v1 file shapes (CD-UKAR-RECEIPT-REFERENCE-CONTRACT):
// budgets, no content echo, if_hash, one hash path, cursor paging, rune-safe cuts.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/wire"
)

// callJSON posts body (marshalled) and decodes the answer into a map.
func callJSON(t *testing.T, mux *http.ServeMux, route string, body map[string]any) (int, string, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	code, out := wirePost(mux, route, string(raw))
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("%s answer is not valid JSON: %v (%s)", route, err, out)
	}
	return code, strings.TrimSuffix(string(out), "\n"), m
}

// deepFile creates a file at a nested relative path and returns rel and abs.
func deepFile(t *testing.T, root, body string) (string, string) {
	t.Helper()
	rel := "internal/infra/httpapi/vault/testdata/deep/receipt_fixture.md"
	abs := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	return rel, abs
}

const secretMarker = "CONTENT-MUST-NOT-ECHO"

func TestWireReceipt_MutationsWithinBudgetAndNoEcho(t *testing.T) {
	root := wireFixture(t)
	mux := wireMux(t, root)
	_, abs := deepFile(t, root, "# Doc\n\n## Sec\nline\n\n## Other\nx\n")
	if len(abs) < 100 {
		t.Fatalf("fixture path too short to test the budget: %d", len(abs))
	}
	big := strings.Repeat(secretMarker+" ", 400)
	cases := []struct {
		route string
		body  map[string]any
	}{
		{"/tools/file.edit-lines", map[string]any{"path": abs, "start_line": 4, "end_line": 4, "new_content": big}},
		{"/tools/file.append-section", map[string]any{"path": abs, "heading": "Sec", "content": big}},
		{"/tools/file.write-section", map[string]any{"path": abs, "heading": "Other", "content": big}},
		{"/tools/file.add-heading", map[string]any{"path": abs, "heading": "New", "level": 2, "content": big}},
		{"/tools/file.add-bullet", map[string]any{"path": abs, "bullet": big, "section": "Sec"}},
		{"/tools/file.create", map[string]any{"path": filepath.Join(filepath.Dir(abs), "created.txt"), "type": "raw", "sections": map[string]any{"body": big}}},
		{"/tools/file.move", map[string]any{"from": filepath.Join(filepath.Dir(abs), "created.txt"), "to": filepath.Join(filepath.Dir(abs), "moved.txt")}},
		{"/tools/file.delete", map[string]any{"path": filepath.Join(filepath.Dir(abs), "moved.txt")}},
	}
	for _, tc := range cases {
		t.Run(filepath.Base(tc.route), func(t *testing.T) {
			tc.body["format"] = "receipt"
			code, out, m := callJSON(t, mux, tc.route, tc.body)
			if code >= 300 {
				t.Fatalf("status %d: %s", code, out)
			}
			t.Logf("receipt (%d chars): %s", len(out), out)
			if len(out) > wire.ReceiptMaxChars {
				t.Fatalf("receipt is %d chars, budget %d: %s", len(out), wire.ReceiptMaxChars, out)
			}
			if strings.Contains(out, secretMarker) || strings.Contains(out, "diff_preview") {
				t.Fatalf("receipt echoes content: %s", out)
			}
			_, hasPath := m["path"]
			_, hasFrom := m["from"]
			_, hasTo := m["to"]
			if m["ok"] != true || hasPath || hasFrom || hasTo || strings.Contains(out, "deep/") {
				t.Fatalf("receipt must be ok and must not echo any path: %s", out)
			}
		})
	}
}

func TestWireReceipt_EditSymbolAndPreviewSwitch(t *testing.T) {
	root := wireFixture(t)
	t.Setenv("FILE_BASE_PATH", root)
	mux := http.NewServeMux()
	lookup := func(string, string) ([]filemanager.DomainMapSymbolInfo, error) {
		return []filemanager.DomainMapSymbolInfo{{Name: "F1", Kind: "func", FQN: "demo.F1", StartLine: 4, EndLine: 6}}, nil
	}
	NewFileManagerWriteHandlers(nil).WithDomainMapLookup(lookup).Register(mux)
	body := map[string]any{"path": "code.go", "symbol": "F1", "new_content": "func F1() int {\n\treturn 41 // " + secretMarker + "\n}", "format": "receipt"}
	code, out, m := callJSON(t, mux, "/tools/file.edit-symbol", body)
	if code != http.StatusOK || len(out) > wire.ReceiptMaxChars || strings.Contains(out, secretMarker) {
		t.Fatalf("edit-symbol receipt broke the contract (status %d): %s", code, out)
	}
	if m["lines_delta"] != float64(0) {
		t.Fatalf("lines_delta want 0: %s", out)
	}
	body = map[string]any{"path": "code.go", "start_line": 1, "end_line": 1, "new_content": "package demo", "format": "receipt", "preview": true}
	_, out, m = callJSON(t, mux, "/tools/file.edit-lines", body)
	if _, ok := m["diff_preview"]; !ok {
		t.Fatalf("preview:true must add the diff preview: %s", out)
	}
}

func TestWireRead_BriefBudgetPlainTextAndPaging(t *testing.T) {
	root := wireFixture(t)
	mux := wireMux(t, root)
	var src strings.Builder
	for i := 1; i <= 2000; i++ {
		fmt.Fprintf(&src, "line %04d \"quoted\" ação %s\n", i, strings.Repeat("x", 70))
	}
	if err := os.WriteFile(filepath.Join(root, "big.txt"), []byte(src.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	var joined []string
	start := 1
	for pages := 0; ; pages++ {
		if pages > 200 {
			t.Fatal("paging does not end")
		}
		_, out, m := callJSON(t, mux, "/tools/file.read", map[string]any{"path": "big.txt", "offset": start, "format": "brief"})
		if len(out) > wire.TotalMaxChars {
			t.Fatalf("brief read is %d chars, budget %d", len(out), wire.TotalMaxChars)
		}
		end, total := int(m["end"].(float64)), int(m["total"].(float64))
		if end-start+1 > wire.ReadLines || end < start {
			t.Fatalf("page %d-%d breaks the 120-line rule", start, end)
		}
		text := m["text"].(string)
		if strings.HasPrefix(text, fmt.Sprintf("%d: ", start)) {
			t.Fatalf("brief text must not carry line numbers by default: %q", text[:20])
		}
		joined = append(joined, text)
		if end >= total {
			break
		}
		start = end + 1
	}
	if got := strings.Join(joined, "\n"); got != src.String() {
		t.Fatalf("paged brief reads do not join to the file: %d vs %d chars", len(got), src.Len())
	}
	_, _, m := callJSON(t, mux, "/tools/file.read", map[string]any{"path": "big.txt", "offset": 7, "limit": 2, "format": "brief", "numbered": true})
	if !strings.HasPrefix(m["text"].(string), "7: line 0007") {
		t.Fatalf("numbered:true must prefix line numbers: %q", m["text"])
	}
}

func TestWireRead_HugeLineCutByRunes(t *testing.T) {
	root := wireFixture(t)
	mux := wireMux(t, root)
	huge := strings.Repeat("çãé€😀\"", 20000)
	if err := os.WriteFile(filepath.Join(root, "huge.txt"), []byte(huge+"\nnext\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, out, m := callJSON(t, mux, "/tools/file.read", map[string]any{"path": "huge.txt", "format": "brief"})
	text := m["text"].(string)
	if len(out) > wire.TotalMaxChars || !strings.Contains(text, "…[+") {
		t.Fatalf("huge line must be cut with a marker within budget (%d chars)", len(out))
	}
	if !utf8.ValidString(text) || strings.ContainsRune(text, utf8.RuneError) {
		t.Fatal("cut split a UTF-8 sequence")
	}
	if m["end"].(float64) != 1 {
		t.Fatalf("end must point at the cut line so the caller continues at line 2: %v", m["end"])
	}
}

func TestWireRead_IfHashUnchangedChangedAndCrossTool(t *testing.T) {
	root := wireFixture(t)
	mux := wireMux(t, root)
	_, _, first := callJSON(t, mux, "/tools/file.read", map[string]any{"path": "code.go", "format": "brief"})
	_, _, again := callJSON(t, mux, "/tools/file.read", map[string]any{"path": "code.go", "format": "brief"})
	h := first["hash"].(string)
	if len(h) != 12 || again["hash"] != h {
		t.Fatalf("hash must be 12 hex and stable: %v %v", h, again["hash"])
	}
	_, out, m := callJSON(t, mux, "/tools/file.read", map[string]any{"path": "code.go", "format": "brief", "if_hash": h})
	if m["unchanged"] != true || len(out) > wire.UnchangedChars {
		t.Fatalf("unchanged answer broke the contract: %s", out)
	}
	_, _, m = callJSON(t, mux, "/tools/file.read", map[string]any{"path": "code.go", "format": "brief", "if_hash": "000000000000"})
	if m["unchanged"] != nil || m["text"] == nil {
		t.Fatal("a wrong if_hash must return the brief read")
	}
	// One hash path: an edit receipt hash is the hash file_read revalidates.
	_, _, rc := callJSON(t, mux, "/tools/file.edit-lines", map[string]any{"path": "code.go", "start_line": 1, "end_line": 1, "new_content": "package demo2", "format": "receipt"})
	_, _, m = callJSON(t, mux, "/tools/file.read", map[string]any{"path": "code.go", "format": "brief", "if_hash": rc["hash"]})
	if m["unchanged"] != true {
		t.Fatalf("receipt hash must match the file_read hash: %v", m)
	}
	if err := os.WriteFile(filepath.Join(root, "code.go"), []byte("package external\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, m = callJSON(t, mux, "/tools/file.read", map[string]any{"path": "code.go", "format": "brief", "if_hash": rc["hash"]})
	if m["unchanged"] != nil || !strings.Contains(m["text"].(string), "external") {
		t.Fatalf("an external write must return the new brief: %v", m)
	}
	_, _, sec := callJSON(t, mux, "/tools/file.read-section", map[string]any{"path": "small.md", "heading": "Sec", "format": "brief"})
	_, out, m = callJSON(t, mux, "/tools/file.read-section", map[string]any{"path": "small.md", "heading": "Sec", "if_hash": sec["hash"]})
	if m["unchanged"] != true || len(out) > wire.UnchangedChars || sec["text"] != "## Sec\nline1\nline2\n" {
		t.Fatalf("section brief/unchanged broke the contract: %v %s", sec, out)
	}
}

func TestWireSearch_CursorPagingJoinsFullResult(t *testing.T) {
	root := wireFixture(t)
	mux := wireMux(t, root)
	var src strings.Builder
	for i := 1; i <= 237; i++ {
		if i%5 == 0 {
			fmt.Fprintf(&src, "needle %d %s\n", i, strings.Repeat("ç", 400))
		} else {
			fmt.Fprintf(&src, "hay %d\n", i)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "hay.txt"), []byte(src.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, full := callJSON(t, mux, "/tools/file.search", map[string]any{"path": "hay.txt", "pattern": "needle"})
	want := int(full["match_count"].(float64))
	seen := map[int]bool{}
	cursor := ""
	for pages := 0; ; pages++ {
		body := map[string]any{"path": "hay.txt", "pattern": "needle", "format": "brief", "cursor": cursor}
		_, out, m := callJSON(t, mux, "/tools/file.search", body)
		hits := m["hits"].([]any)
		if len(hits) > wire.SearchCap || len(out) > wire.TotalMaxChars || int(m["total"].(float64)) != want {
			t.Fatalf("page broke the contract: %d hits, %d chars", len(hits), len(out))
		}
		for _, raw := range hits {
			hit := raw.(map[string]any)
			line := int(hit["line"].(float64))
			if seen[line] {
				t.Fatalf("hit at line %d repeated", line)
			}
			seen[line] = true
			if hit["ref"] != wire.FileRef("hay.txt", line, line) || !strings.Contains(hit["text"].(string), "…[+") {
				t.Fatalf("hit shape wrong: %v", hit)
			}
		}
		if m["next"] == nil {
			break
		}
		cursor = m["next"].(string)
	}
	if len(seen) != want {
		t.Fatalf("paging lost hits: %d of %d", len(seen), want)
	}
	code, _, _ := callJSON(t, mux, "/tools/file.search", map[string]any{"path": "hay.txt", "pattern": "needle", "format": "brief", "cursor": "bad"})
	if code != http.StatusBadRequest {
		t.Fatalf("invalid cursor want 400, got %d", code)
	}
}

func TestWire_InvalidFormatAndFieldsProjection(t *testing.T) {
	root := wireFixture(t)
	mux := wireMux(t, root)
	code, _, _ := callJSON(t, mux, "/tools/file.read", map[string]any{"path": "code.go", "format": "tiny"})
	if code != http.StatusBadRequest {
		t.Fatalf("invalid format want 400, got %d", code)
	}
	_, _, m := callJSON(t, mux, "/tools/file.read", map[string]any{"path": "code.go", "format": "brief", "fields": []string{"hash", "total"}})
	if len(m) != 2 || m["hash"] == nil || m["total"] == nil {
		t.Fatalf("fields must project the answer: %v", m)
	}
	code, out, _ := callJSON(t, mux, "/tools/file.read", map[string]any{"path": "missing.txt", "format": "brief"})
	if code != http.StatusNotFound || !strings.Contains(out, "file not found") {
		t.Fatalf("brief errors must keep the legacy status and text: %d %s", code, out)
	}
}
