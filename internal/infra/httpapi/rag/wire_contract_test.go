package raghttp

// Contract tests for the wire contract v1 search shapes (CD-UKAR-RECEIPT-REFERENCE-CONTRACT):
// hits are references plus one short line, within the hit cap and the budget.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/wire"
)

func wireCall(t *testing.T, mux *http.ServeMux, route, body, ws string) (int, string, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, route, strings.NewReader(body))
	if ws != "" {
		req.Header.Set("X-Ukar-Workspace", ws)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("%s answer is not valid JSON: %v (%s)", route, err, w.Body.String())
	}
	return w.Code, strings.TrimSuffix(w.Body.String(), "\n"), m
}

// hitsOf checks the common brief rules and returns the hits.
func hitsOf(t *testing.T, out string, m map[string]any) []map[string]any {
	t.Helper()
	if len(out) > wire.TotalMaxChars {
		t.Fatalf("brief search is %d chars, budget %d", len(out), wire.TotalMaxChars)
	}
	raw := m["hits"].([]any)
	if len(raw) > wire.SearchCap || m["total"] == nil {
		t.Fatalf("brief search broke the hit cap or lost total: %s", out)
	}
	hits := make([]map[string]any, 0, len(raw))
	for _, h := range raw {
		hit := h.(map[string]any)
		text := hit["text"].(string)
		if utf8.RuneCountInString(text) > wire.HitTextChars+20 || !utf8.ValidString(text) {
			t.Fatalf("hit text not cut safely: %d runes", utf8.RuneCountInString(text))
		}
		hits = append(hits, hit)
	}
	return hits
}

func TestWireOracleSearch_BriefRefsAndCap(t *testing.T) {
	mux := http.NewServeMux()
	NewRagOracleHandlers(&ragFakeSvc{results: wireOracleResults(14)}).Register(mux)
	_, out, m := wireCall(t, mux, "/tools/rag.oracle-search", `{"query":"edit","format":"brief"}`, "")
	hits := hitsOf(t, out, m)
	if len(hits) == 0 || hits[0]["ref"] != "ref:oracle:guide-0.md#0" || hits[0]["title"] != "Guide 0 / tool_0" {
		t.Fatalf("oracle hit shape wrong: %v", hits[0])
	}
	if !strings.Contains(hits[0]["text"].(string), "…[+") || strings.Contains(out, "synthesis") {
		t.Fatalf("brief must cut chunk text and drop the full synthesis: %s", out)
	}
}

func TestWireDomainmapRAGSearch_BriefRefWhenContentHasFileLine(t *testing.T) {
	mux := http.NewServeMux()
	NewDomainMapRAGSearchHandlers(wireDMSearchSvc{results: wireDMResults(12)}).Register(mux)
	_, out, m := wireCall(t, mux, "/tools/domainmap.rag-search", `{"workspace_id":"ws","query":"q","format":"brief"}`, "")
	hits := hitsOf(t, out, m)
	if hits[0]["ref"] != "ref:file:/ws/pkg/f0.go#L10-10" || hits[0]["fqn"] != "pkg.F0" {
		t.Fatalf("hit with file marker must carry a ref: %v", hits[0])
	}
	if _, ok := hits[1]["ref"]; ok || hits[1]["fqn"] != "pkg.F1" {
		t.Fatalf("hit without a file marker must carry only the fqn: %v", hits[1])
	}
}

func TestWireDomainmapQuery_BriefRefFromEntitySpan(t *testing.T) {
	mux := http.NewServeMux()
	buildHandlers(&fakeAnalyzer{}, &fakeQuerier{results: wireQueryResults(12)}, &fakeImpacter{}, &fakeViewRepo{}, &fakeEntityQuerier{}).Register(mux)
	_, out, m := wireCall(t, mux, "/tools/domainmap.query", `{"workspace_id":"ws","query":"q","format":"brief"}`, "")
	hits := hitsOf(t, out, m)
	if hits[0]["ref"] != "ref:file:pkg/f0.go#L3-3" || hits[0]["text"] != "func F0 (pkg)" {
		t.Fatalf("query hit shape wrong: %v", hits[0])
	}
}

// wireRoots is a scripted SnippetRootsResolver.
type wireRoots struct{ roots []string }

func (f wireRoots) RootsForWorkspace(context.Context, string) ([]string, error) { return f.roots, nil }

func TestWireSnippet_RefParameter(t *testing.T) {
	t.Setenv("FILE_BASE_PATH", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("l1\nl2\nl3\nl4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	NewRAGSnippetHandlers().WithGroupRoots(wireRoots{roots: []string{dir}}).Register(mux)
	code, out, m := wireCall(t, mux, "/tools/rag.snippet", `{"ref":"ref:file:a.go#L2-3"}`, "ws")
	lines, _ := m["lines"].([]any)
	if code != http.StatusOK || len(lines) != 2 || lines[0].(map[string]any)["text"] != "l2" {
		t.Fatalf("ref read wrong (%d): %s", code, out)
	}
	for _, tc := range []struct {
		body, ws string
		want     int
	}{
		{`{"ref":"ref:file:../../etc/passwd#L1-1"}`, "ws", http.StatusBadRequest},
		{`{"ref":"ref:file:a.go#L2-3"}`, "", http.StatusBadRequest},
		{`{"ref":"ref:file:a.go"}`, "ws", http.StatusBadRequest},
		{`{"ref":"oracle:guide.md#0"}`, "ws", http.StatusUnprocessableEntity},
	} {
		if code, out, _ := wireCall(t, mux, "/tools/rag.snippet", tc.body, tc.ws); code != tc.want {
			t.Errorf("%s: want %d, got %d (%s)", tc.body, tc.want, code, out)
		}
	}
	if _, out, _ := wireCall(t, mux, "/tools/rag.snippet", `{"ref":"oracle:guide.md#0"}`, "ws"); !strings.Contains(out, "ref_read") {
		t.Errorf("oracle ref error must reach the caller with its message: %s", out)
	}
}

func TestWireSnippet_BriefBudgetPagesJoinRange(t *testing.T) {
	t.Setenv("FILE_BASE_PATH", "")
	dir := t.TempDir()
	var src strings.Builder
	for i := 1; i <= 2000; i++ {
		src.WriteString("line " + strings.Repeat("ç", 60) + " \"q\" " + string(rune('a'+i%26)) + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "big.go"), []byte(src.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	NewRAGSnippetHandlers().WithGroupRoots(wireRoots{roots: []string{dir}}).Register(mux)
	var parts []string
	start := 1
	for pages := 0; ; pages++ {
		if pages > 100 {
			t.Fatal("snippet paging does not end")
		}
		body := `{"ref":"ref:file:big.go#L` + strconv.Itoa(start) + `-2000","format":"brief"}`
		code, out, m := wireCall(t, mux, "/tools/rag.snippet", body, "ws")
		if code != http.StatusOK || len(out) > wire.TotalMaxChars {
			t.Fatalf("brief snippet broke the budget (%d, %d chars)", code, len(out))
		}
		parts = append(parts, m["text"].(string))
		if m["next"] == nil {
			break
		}
		start = int(m["next"].(float64))
	}
	want := strings.TrimSuffix(src.String(), "\n")
	if got := strings.Join(parts, "\n"); got != want {
		t.Fatalf("brief snippet pages do not join to the range: %d vs %d chars", len(got), len(want))
	}
}
