package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/oraclestale"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// fakeOracleStaleStore is an in-memory oraclestale.GuideStatusStore for the
// oracle.stale-* HTTP e2e tests (mirrors oraclestale's own unexported
// fakeStore, reimplemented here since that one is package-private to
// oraclestale's tests).
type fakeOracleStaleStore struct {
	mu   sync.Mutex
	rows map[string]oraclestale.GuideStatus
}

func newFakeOracleStaleStore() *fakeOracleStaleStore {
	return &fakeOracleStaleStore{rows: make(map[string]oraclestale.GuideStatus)}
}

func (f *fakeOracleStaleStore) Upsert(_ context.Context, s oraclestale.GuideStatus) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows[s.ToolName] = s
	return nil
}

func (f *fakeOracleStaleStore) Get(_ context.Context, toolName string) (oraclestale.GuideStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.rows[toolName]
	if !ok {
		return oraclestale.GuideStatus{}, oracleStaleNotFoundErr(toolName)
	}
	return s, nil
}

func (f *fakeOracleStaleStore) ListByStatus(_ context.Context, status string) ([]oraclestale.GuideStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []oraclestale.GuideStatus
	for _, s := range f.rows {
		if string(s.Status) == status {
			out = append(out, s)
		}
	}
	return out, nil
}

type oracleStaleNotFoundErrType string

func (e oracleStaleNotFoundErrType) Error() string {
	return "fakeOracleStaleStore: not found: " + string(e)
}

func oracleStaleNotFoundErr(toolName string) error { return oracleStaleNotFoundErrType(toolName) }

// fakeOracleStaleRelatedTools is a static oraclestale.RelatedToolsSource for
// the e2e tests.
type fakeOracleStaleRelatedTools struct {
	data map[string][]string
}

func (f fakeOracleStaleRelatedTools) ListGuideRelatedTools(_ context.Context) (map[string][]string, error) {
	return f.data, nil
}

func oracleStaleServer(t *testing.T, guides map[string][]string) (*httptest.Server, *fakeOracleStaleStore) {
	t.Helper()
	store := newFakeOracleStaleStore()
	related := fakeOracleStaleRelatedTools{data: guides}
	tracker := oraclestale.NewStatusTracker(store, related)
	report := oraclestale.NewStaleReportService(tracker, related)

	mux := http.NewServeMux()
	httpapi.NewOracleStaleHandlers(tracker, report).Register(mux)
	return httptest.NewServer(mux), store
}

func postOracleStaleJSON(t *testing.T, srv *httptest.Server, path, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(srv.URL+path, "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("post %s: %v", path, err)
	}
	return resp
}

type staleReportOut struct {
	Entries []struct {
		ToolName        string   `json:"ToolName"`
		GuideDocIDs     []string `json:"GuideDocIDs"`
		LastCommitSHA   string   `json:"LastCommitSHA"`
		LastCommitFiles []string `json:"LastCommitFiles"`
	} `json:"Entries"`
	TotalNeedsReview int `json:"TotalNeedsReview"`
}

// TestOracleStale_MarkThenReport_ShowsEvidenceAndCrossGuideExpansion covers
// acceptance criteria 1 (mark propagates to a real tool-name extraction
// scenario handled by the caller) and 3 (mark/report work e2e): a commit
// touching tool.x's handler marks tool.x AND tool.y (they share guide-a),
// and oracle.stale-report surfaces both with full commit evidence.
func TestOracleStale_MarkThenReport_ShowsEvidenceAndCrossGuideExpansion(t *testing.T) {
	srv, _ := oracleStaleServer(t, map[string][]string{
		"guide-a": {"tool.x", "tool.y"},
	})
	defer srv.Close()

	resp := postOracleStaleJSON(t, srv, "/tools/oracle.stale-mark", `{"tool_names":["tool.x"],"commit_sha":"sha1","files":["handler.go"]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stale-mark status = %d", resp.StatusCode)
	}

	reportResp, err := http.Get(srv.URL + "/tools/oracle.stale-report")
	if err != nil {
		t.Fatalf("get stale-report: %v", err)
	}
	var report staleReportOut
	if err := json.NewDecoder(reportResp.Body).Decode(&report); err != nil {
		t.Fatalf("decode report: %v", err)
	}

	if report.TotalNeedsReview != 2 {
		t.Fatalf("TotalNeedsReview = %d, want 2 (%+v)", report.TotalNeedsReview, report)
	}
	names := map[string]bool{}
	for _, e := range report.Entries {
		names[e.ToolName] = true
		if e.LastCommitSHA != "sha1" {
			t.Errorf("entry %q LastCommitSHA = %q, want sha1", e.ToolName, e.LastCommitSHA)
		}
	}
	if !names["tool.x"] || !names["tool.y"] {
		t.Errorf("report entries = %+v, want tool.x and tool.y (shared guide-a)", report.Entries)
	}
}

// TestOracleStale_Resolve_RemovesFromReport covers acceptance criteria 3:
// resolving a tool drains it from the needs_review report.
func TestOracleStale_Resolve_RemovesFromReport(t *testing.T) {
	srv, _ := oracleStaleServer(t, map[string][]string{"guide-a": {"tool.x"}})
	defer srv.Close()

	postOracleStaleJSON(t, srv, "/tools/oracle.stale-mark", `{"tool_names":["tool.x"],"commit_sha":"sha1","files":["a.go"]}`)

	resp := postOracleStaleJSON(t, srv, "/tools/oracle.stale-resolve", `{"tool_name":"tool.x"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stale-resolve status = %d", resp.StatusCode)
	}

	reportResp, err := http.Get(srv.URL + "/tools/oracle.stale-report")
	if err != nil {
		t.Fatalf("get stale-report: %v", err)
	}
	var report staleReportOut
	if err := json.NewDecoder(reportResp.Body).Decode(&report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if report.TotalNeedsReview != 0 {
		t.Fatalf("TotalNeedsReview = %d, want 0 after resolve (%+v)", report.TotalNeedsReview, report)
	}
}

func TestOracleStale_Mark_EmptyToolNames_400(t *testing.T) {
	srv, _ := oracleStaleServer(t, nil)
	defer srv.Close()

	resp := postOracleStaleJSON(t, srv, "/tools/oracle.stale-mark", `{"tool_names":[],"commit_sha":"sha1"}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestOracleStale_Resolve_EmptyToolName_400(t *testing.T) {
	srv, _ := oracleStaleServer(t, nil)
	defer srv.Close()

	resp := postOracleStaleJSON(t, srv, "/tools/oracle.stale-resolve", `{"tool_name":""}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}
