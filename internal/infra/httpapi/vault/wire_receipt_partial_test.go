package vaulthttp

// A done write never becomes an error because its receipt read-back failed, and a
// search cursor is bound to the file hash (CD-UKAR-RECEIPT-REFERENCE-CONTRACT).

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/wire"
)

func TestWireReceipt_PartialWhenReadBackFails(t *testing.T) {
	root := wireFixture(t)
	t.Setenv("FILE_BASE_PATH", root)
	h := NewFileManagerWriteHandlers(nil)
	h.fingerprint = func(string) (string, int, error) { return "", 0, errors.New("forced read-back failure") }
	mux := http.NewServeMux()
	h.Register(mux)

	body := map[string]any{"path": "code.go", "start_line": 1, "end_line": 1, "new_content": "package once\n// added once", "format": "receipt"}
	code, out, m := callJSON(t, mux, "/tools/file.edit-lines", body)
	if code != http.StatusOK || m["ok"] != true || m["receipt_partial"] != true {
		t.Fatalf("a done write must answer 200 ok with receipt_partial: %d %s", code, out)
	}
	if v, ok := m["hash"]; !ok || v != nil || m["total_lines"] != nil || m["lines_delta"] != float64(1) {
		t.Fatalf("partial receipt must carry null hash and total, and the known delta: %s", out)
	}
	data, err := os.ReadFile(filepath.Join(root, "code.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "// added once") != 1 || strings.HasPrefix(string(data), "package demo") {
		t.Fatalf("the edit must be applied exactly once:\n%s", data)
	}

	code, out, m = callJSON(t, mux, "/tools/file.append-section", map[string]any{"path": "small.md", "heading": "Sec", "content": "more", "format": "receipt"})
	if code != http.StatusOK || m["receipt_partial"] != true || m["lines_delta"] != nil {
		t.Fatalf("partial append receipt wrong: %d %s", code, out)
	}
	code, out, m = callJSON(t, mux, "/tools/file.move", map[string]any{"from": "small.txt", "to": "moved.txt", "format": "receipt"})
	if code != http.StatusOK || m["receipt_partial"] != true || m["hash"] != nil {
		t.Fatalf("partial move receipt wrong: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(root, "moved.txt")); err != nil {
		t.Fatalf("the move must be applied: %v", err)
	}
}

func TestWireSearch_StaleCursorAfterEdit(t *testing.T) {
	root := wireFixture(t)
	mux := wireMux(t, root)
	var src strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&src, "needle %d\n", i)
	}
	hay := filepath.Join(root, "hay.txt")
	if err := os.WriteFile(hay, []byte(src.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	query := map[string]any{"path": "hay.txt", "pattern": "needle", "format": "brief"}
	_, out, first := callJSON(t, mux, "/tools/file.search", query)
	hash, _ := first["hash"].(string)
	next, _ := first["next"].(string)
	if len(hash) != 12 || !strings.HasSuffix(next, "."+hash[:wire.CursorHashLen]) {
		t.Fatalf("first page must carry the hash and a hash-bound cursor: %s", out)
	}
	if err := os.WriteFile(hay, []byte("needle 0\n"+src.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	query["cursor"] = next
	code, out, _ := callJSON(t, mux, "/tools/file.search", query)
	if code != http.StatusConflict || !strings.Contains(out, wire.ErrCursorStale) {
		t.Fatalf("a cursor of a changed file must give 409 cursor_stale: %d %s", code, out)
	}
	delete(query, "cursor")
	_, _, again := callJSON(t, mux, "/tools/file.search", query)
	if again["hash"] == hash || again["total"] != float64(31) {
		t.Fatalf("a repeated search must see the new file: %v", again)
	}
}
