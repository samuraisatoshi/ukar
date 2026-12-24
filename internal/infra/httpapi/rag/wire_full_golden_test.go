package raghttp

// Golden tests for the wire contract v1 (CD-UKAR-RECEIPT-REFERENCE-CONTRACT):
// format=full (the HTTP default) must stay byte-identical to the legacy output.

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

var updateWireGolden = flag.Bool("update-wire-golden", false, "rewrite testdata/wire_full goldens")

// wireDMSearchSvc is a scripted RAGSearchSvc.
type wireDMSearchSvc struct {
	results []domainmap.DomainMapSearchResult
}

func (f wireDMSearchSvc) Search(context.Context, string, string, int) ([]domainmap.DomainMapSearchResult, error) {
	return f.results, nil
}

// wireOracleResults builds n oracle hits with long text and guide metadata.
func wireOracleResults(n int) []domrag.Result {
	out := make([]domrag.Result, 0, n)
	types := []string{"overview", "parameters", "errors", ""}
	for i := 0; i < n; i++ {
		out = append(out, domrag.Result{Score: float32(0.9) - float32(i)/100, Chunk: domrag.Chunk{
			ID: fmt.Sprintf("guide-%d.md#%d", i, i), DocID: fmt.Sprintf("guide-%d.md", i), Index: i,
			Text:     strings.Repeat(fmt.Sprintf("oracle text %d with \"quotes\" and ação. ", i), 40),
			Metadata: map[string]string{"title": fmt.Sprintf("Guide %d", i), "tool_name": fmt.Sprintf("tool_%d", i), "chunk_type": types[i%len(types)]},
		}})
	}
	return out
}

// wireDMResults builds n domainmap rag-search hits, half with a file/line marker.
func wireDMResults(n int) []domainmap.DomainMapSearchResult {
	out := make([]domainmap.DomainMapSearchResult, 0, n)
	for i := 0; i < n; i++ {
		c := fmt.Sprintf("fragment %d ", i) + strings.Repeat("x", 300)
		if i%2 == 0 {
			c = fmt.Sprintf("func F%d pkg.F%d (file: /ws/pkg/f%d.go, line: %d) calls: a, b", i, i, i, 10+i)
		}
		out = append(out, domainmap.DomainMapSearchResult{EntityID: fmt.Sprintf("pkg.F%d", i), WorkspaceID: "ws", Content: c, Score: 0.5})
	}
	return out
}

// wireQueryResults builds n scored entities.
func wireQueryResults(n int) []dmapp.ScoredEntity {
	out := make([]dmapp.ScoredEntity, 0, n)
	for i := 0; i < n; i++ {
		e, _ := domainmap.NewCodeEntity(fmt.Sprintf("pkg.F%d", i), domainmap.EntityKindFunc, fmt.Sprintf("F%d", i), "pkg", fmt.Sprintf("pkg/f%d.go", i), 3+i, "ws", "", nil)
		out = append(out, dmapp.ScoredEntity{Entity: e, Score: 0.7})
	}
	return out
}

// wireRAGMux wires the handlers under test with scripted ports.
func wireRAGMux(t *testing.T) (*http.ServeMux, string) {
	t.Setenv("FILE_BASE_PATH", "")
	t.Helper()
	dir := t.TempDir()
	var src strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&src, "line %d of the snippet fixture\n", i)
	}
	if err := os.WriteFile(filepath.Join(dir, "snip.go"), []byte(src.String()), 0o644); err != nil {
		t.Fatalf("write snippet fixture: %v", err)
	}
	mux := http.NewServeMux()
	NewRagOracleHandlers(&ragFakeSvc{results: wireOracleResults(7)}).Register(mux)
	NewDomainMapRAGSearchHandlers(wireDMSearchSvc{results: wireDMResults(12)}).Register(mux)
	buildHandlers(&fakeAnalyzer{}, &fakeQuerier{results: wireQueryResults(12)}, &fakeImpacter{}, &fakeViewRepo{}, &fakeEntityQuerier{}).Register(mux)
	NewRAGSnippetHandlers().WithGroupRoots(wireRoots{roots: []string{dir}}).Register(mux)
	return mux, dir
}

func wirePost(mux *http.ServeMux, route, body string) (int, []byte) {
	req := httptest.NewRequest(http.MethodPost, route, strings.NewReader(body))
	req.Header.Set("X-Ukar-Workspace", "ws") // rag.snippet confines reads to the workspace roots
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w.Code, w.Body.Bytes()
}

var wireFullCases = []struct{ name, route, body string }{
	{"oracle_search", "/tools/rag.oracle-search", `{"query":"how to edit"}`},
	{"dm_rag_search", "/tools/domainmap.rag-search", `{"workspace_id":"ws","query":"edit"}`},
	{"dm_query", "/tools/domainmap.query", `{"workspace_id":"ws","query":"edit"}`},
	{"snippet", "/tools/rag.snippet", `{"path":"<DIR>/snip.go","start_line":3,"end_line":5,"context_lines":1}`},
	{"snippet_missing", "/tools/rag.snippet", `{"path":"<DIR>/none.go","start_line":3,"end_line":5}`},
}

// TestWireFull_ByteIdenticalToLegacy proves format=full (sent or omitted)
// returns exactly the bytes captured before the contract existed.
func TestWireFull_ByteIdenticalToLegacy(t *testing.T) {
	for _, tc := range wireFullCases {
		for _, variant := range []string{"omitted", "explicit"} {
			t.Run(tc.name+"/"+variant, func(t *testing.T) {
				mux, dir := wireRAGMux(t)
				body := strings.ReplaceAll(tc.body, "<DIR>", dir)
				if variant == "explicit" {
					body = `{"format":"full",` + strings.TrimPrefix(body, "{")
				}
				code, raw := wirePost(mux, tc.route, body)
				got := append([]byte(fmt.Sprintf("status=%d\n", code)), bytes.ReplaceAll(raw, []byte(dir), []byte("<DIR>"))...)
				golden := filepath.Join("testdata", "wire_full", tc.name+".golden")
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
			})
		}
	}
}
