package raghttp

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/ref"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

type snippetOracleStore map[string]string

func (s snippetOracleStore) GetOracle(_ context.Context, id string) (vector.Match, bool, error) {
	text, ok := s[id]
	return vector.Match{ID: id, Metadata: map[string]string{"_text": text}}, ok, nil
}

func TestSnippet_OracleRefThroughRegistry(t *testing.T) {
	t.Setenv("FILE_BASE_PATH", "")
	reg := ref.NewRegistry()
	reg.Register(ref.NewOracleResolver(snippetOracleStore{"g.md#1": "one\ntwo\nthree\n"},
		func(m vector.Match) string { return m.Metadata["_text"] }))
	mux := http.NewServeMux()
	NewRAGSnippetHandlers().WithRefs(reg).Register(mux)

	code, out, m := wireCall(t, mux, "/tools/rag.snippet", `{"ref":"ref:oracle:g.md#1"}`, "ws")
	lines, _ := m["lines"].([]any)
	if code != http.StatusOK || len(lines) != 3 || m["path"] != "ref:oracle:g.md#1" {
		t.Fatalf("full oracle snippet wrong (%d): %s", code, out)
	}
	code, out, m = wireCall(t, mux, "/tools/rag.snippet", `{"ref":"oracle:g.md#1","start_line":2,"end_line":2,"format":"brief"}`, "ws")
	if code != http.StatusOK || m["text"] != "two" || m["start"] != float64(2) {
		t.Fatalf("brief oracle line page wrong (%d): %s", code, out)
	}
	code, out, _ = wireCall(t, mux, "/tools/rag.snippet", `{"ref":"ref:oracle:nope#0"}`, "ws")
	if code != http.StatusNotFound || !strings.Contains(out, "nope#0") {
		t.Fatalf("unknown oracle id must give 404 with the id: %d %s", code, out)
	}
}
