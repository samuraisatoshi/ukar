package raghttp

// Rules under test: 12-Scope-Docs/CD-RAGINDEX-ROOT-SCOPED-PRUNE.md (Decision 6).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
)

type fakeRAGIndexJobs struct{ view dmapp.RAGIndexJobView }

func (f *fakeRAGIndexJobs) Start(context.Context, string, bool) (dmapp.RAGIndexJobView, bool, error) {
	return f.view, true, nil
}

func (f *fakeRAGIndexJobs) Status(string, string) (dmapp.RAGIndexJobView, bool) { return f.view, true }

// ragIndexStatus calls the status endpoint and returns the HTTP code, the raw body and the
// decoded response (the body is read once, so the raw text can still be inspected).
func ragIndexStatus(t *testing.T, view dmapp.RAGIndexJobView) (int, string, dmRAGIndexStatusResp) {
	t.Helper()
	mux := http.NewServeMux()
	NewDomainMapRAGIndexHandlers(&fakeRAGIndexJobs{view: view}).Register(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/tools/domainmap.rag-index-status", jsonBody(t, map[string]any{"workspace_id": "ws"})))
	raw := w.Body.String()
	var resp dmRAGIndexStatusResp
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	return w.Code, raw, resp
}

func TestRAGIndexStatus_ReportsWhatTheRunSkippedAndCleaned(t *testing.T) {
	code, raw, resp := ragIndexStatus(t, dmapp.RAGIndexJobView{
		JobID: "j1", WorkspaceID: "ws", Status: dmapp.RAGIndexJobDone, IndexedCount: 19000, Total: 19000,
		StartedAt: time.Now(), SkippedOrphan: 213000, DeletedStale: 41000, MoreStale: true,
	})
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, raw)
	}
	if resp.SkippedOrphan != 213000 || resp.DeletedStale != 41000 || !resp.MoreStale || resp.Total != 19000 {
		t.Errorf("resp = %+v, want the run's counters", resp)
	}
}

// The counters of a run that skipped and removed nothing are still stated, so a client can
// tell 'nothing to clean' from 'field missing'; more_stale only appears when it is true.
func TestRAGIndexStatus_ZeroCountersAreStatedAndMoreStaleIsOmitted(t *testing.T) {
	_, body, _ := ragIndexStatus(t, dmapp.RAGIndexJobView{JobID: "j2", WorkspaceID: "ws", Status: dmapp.RAGIndexJobDone, StartedAt: time.Now()})
	for _, want := range []string{`"skipped_orphan":0`, `"deleted_stale":0`} {
		if !strings.Contains(body, want) {
			t.Errorf("body %s lacks %s", body, want)
		}
	}
	if strings.Contains(body, "more_stale") {
		t.Errorf("body %s must omit more_stale when false", body)
	}
}
