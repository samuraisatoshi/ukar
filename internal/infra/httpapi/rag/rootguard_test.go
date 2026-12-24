package raghttp

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// recordingAnalyzer records whether Analyze was called and with what Root.
type recordingAnalyzer struct {
	called  bool
	gotRoot string
}

func (a *recordingAnalyzer) Analyze(_ *http.Request, opts domainmap.ExtractOptions) (domainmap.Snapshot, error) {
	a.called = true
	a.gotRoot = opts.Root
	return domainmap.Snapshot{}, nil
}

func analyzeBody(root string) string {
	return `{"workspace_id":"w","root":` + strconvQuote(root) + `}`
}

// strconvQuote avoids importing strconv just for one quote; JSON-safe enough for
// test paths (no embedded quotes/backslashes on the temp dirs used here).
func strconvQuote(s string) string { return `"` + s + `"` }

func TestConfineRoot(t *testing.T) {
	base := t.TempDir()
	sub := filepath.Join(base, "pkg")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()

	if _, err := confineRoot(base, sub); err != nil {
		t.Errorf("in-base subdir must be allowed, got %v", err)
	}
	if _, err := confineRoot(base, base); err != nil {
		t.Errorf("base itself must be allowed, got %v", err)
	}
	if _, err := confineRoot(base, outside); err == nil {
		t.Error("out-of-base absolute root must be rejected")
	}
	if _, err := confineRoot(base, filepath.Join(base, "..")); err == nil {
		t.Error("parent traversal must be rejected")
	}
	if _, err := confineRoot(base, filepath.Join(base, "nope")); err == nil {
		t.Error("non-existent root must be rejected")
	}
	if _, err := confineRoot("", sub); err == nil {
		t.Error("empty base must be rejected (fail-closed)")
	}
}

func TestHandleAnalyze_InBaseAccepted(t *testing.T) {
	base := t.TempDir()
	sub := filepath.Join(base, "pkg")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	fake := &recordingAnalyzer{}
	h := &DomainMapHandlers{analyzer: fake, analyzeBase: base}

	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/tools/domain-map-analyze", strings.NewReader(analyzeBody(sub)))
	h.handleAnalyze(rec, r)

	if rec.Code != http.StatusOK {
		t.Fatalf("in-base root: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	if !fake.called {
		t.Error("analyzer must be invoked for an in-base root")
	}
}

func TestHandleAnalyze_OutOfBaseRejectedNoPathLeak(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir() // a different absolute path outside base
	fake := &recordingAnalyzer{}
	h := &DomainMapHandlers{analyzer: fake, analyzeBase: base}

	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/tools/domain-map-analyze", strings.NewReader(analyzeBody(outside)))
	h.handleAnalyze(rec, r)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("out-of-base root: want 400, got %d", rec.Code)
	}
	if fake.called {
		t.Error("analyzer MUST NOT be invoked for an out-of-base root")
	}
	if strings.Contains(rec.Body.String(), outside) {
		t.Errorf("error body must not disclose the resolved path: %s", rec.Body.String())
	}
}

func TestHandleAnalyze_TraversalRejected(t *testing.T) {
	base := t.TempDir()
	fake := &recordingAnalyzer{}
	h := &DomainMapHandlers{analyzer: fake, analyzeBase: base}

	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/tools/domain-map-analyze",
		strings.NewReader(analyzeBody("../../etc")))
	h.handleAnalyze(rec, r)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("traversal root: want 400, got %d", rec.Code)
	}
	if fake.called {
		t.Error("analyzer MUST NOT be invoked for a traversal root")
	}
}
