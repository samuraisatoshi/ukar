package raghttp

// Handler-level tests for CD-DOMAINMAP-ASYNC-CAP-SKIP-SILENT: the async start
// endpoints must never answer 202 with an empty job id when the fleet cap is
// full. They drive the real job managers through the real handlers over HTTP.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

type capClock struct{}

func (capClock) Now() time.Time { return time.Now() }

// blockingRunner satisfies dmapp's unexported analyzeRunner: Analyze blocks
// until released, keeping a started job in the running state.
type blockingRunner struct{ release chan struct{} }

func (b *blockingRunner) Analyze(ctx context.Context, _ domainmap.ExtractOptions) (domainmap.Snapshot, error) {
	select {
	case <-b.release:
	case <-ctx.Done():
	}
	return domainmap.Snapshot{}, nil
}

// errAnalyzeAllPort / errAnalyzeJobPort return a fixed error from Start.
type errAnalyzeAllPort struct{ err error }

func (p errAnalyzeAllPort) Start(context.Context, string, []dmapp.AnalyzeAllTarget) (dmapp.AnalyzeAllJobView, bool, error) {
	return dmapp.AnalyzeAllJobView{}, false, p.err
}
func (p errAnalyzeAllPort) Status(string, string) (dmapp.AnalyzeAllJobView, bool) {
	return dmapp.AnalyzeAllJobView{}, false
}

type errAnalyzeJobPort struct{ err error }

func (p errAnalyzeJobPort) Start(context.Context, string, domainmap.ExtractOptions) (dmapp.AnalyzeJobView, bool, error) {
	return dmapp.AnalyzeJobView{}, false, p.err
}
func (p errAnalyzeJobPort) Status(string, string) (dmapp.AnalyzeJobView, bool) {
	return dmapp.AnalyzeJobView{}, false
}

func newCapRootSvc(t *testing.T, base string, workspaces ...string) *dmapp.DomainRootService {
	t.Helper()
	svc := dmapp.NewDomainRootService(newFakeDomainRootRepo())
	for _, ws := range workspaces {
		if _, err := svc.AddRoot(context.Background(), ws, "root", base, "go"); err != nil {
			t.Fatalf("AddRoot %s: %v", ws, err)
		}
	}
	return svc
}

func capPost(mux *http.ServeMux, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// decodeAccepted asserts a 202 whose body has the workspace id and a non-empty
// job id, and returns (job_id, status).
func decodeAccepted(t *testing.T, rec *httptest.ResponseRecorder, wantWS string) (string, string) {
	t.Helper()
	if rec.Code != http.StatusAccepted {
		t.Fatalf("want 202, got %d (%s)", rec.Code, rec.Body)
	}
	var body struct {
		WorkspaceID string `json:"workspace_id"`
		JobID       string `json:"job_id"`
		Status      string `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body)
	}
	if body.JobID == "" || body.WorkspaceID != wantWS {
		t.Fatalf("202 must carry workspace %q and a non-empty job id, got %+v", wantWS, body)
	}
	return body.JobID, body.Status
}

// assertCapacityRefusal checks the documented capacity answer: 429, a
// Retry-After header, and a JSON body with the workspace id, a message and the
// same retry value, and never a job id.
func assertCapacityRefusal(t *testing.T, rec *httptest.ResponseRecorder, wantWS string) {
	t.Helper()
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("want 429, got %d (%s)", rec.Code, rec.Body)
	}
	want := strconv.Itoa(capacityRetryAfterSeconds)
	if got := rec.Header().Get("Retry-After"); got != want {
		t.Fatalf("Retry-After header: want %q, got %q", want, got)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body)
	}
	if body["workspace_id"] != wantWS {
		t.Fatalf("body workspace_id: want %q, got %v", wantWS, body["workspace_id"])
	}
	if v, ok := body["retry_after_seconds"].(float64); !ok || int(v) != capacityRetryAfterSeconds {
		t.Fatalf("body retry_after_seconds: want %d, got %v", capacityRetryAfterSeconds, body["retry_after_seconds"])
	}
	if msg, _ := body["error"].(string); msg == "" {
		t.Fatalf("body must carry an error message: %s", rec.Body)
	}
	if id, present := body["job_id"]; present && id != "" {
		t.Fatalf("a capacity refusal must never carry a job id, got %v", id)
	}
}

func TestAnalyzeAllAsync_CapacityScenarioOverHTTP(t *testing.T) {
	base := t.TempDir()
	runner := &blockingRunner{release: make(chan struct{})}
	mgr := dmapp.NewAnalyzeAllJobManager(runner, capClock{}).WithMaxConcurrent(1)
	h := NewDomainMapAnalyzeAllJobHandlers(mgr, &fakeWsRepo{dir: base}, base, newCapRootSvc(t, base, "ws-a", "ws-b"))
	mux := http.NewServeMux()
	h.Register(mux)
	const path = "/tools/domainmap.analyze-all-async"

	idA, statusA := decodeAccepted(t, capPost(mux, path, `{"workspace_id":"ws-a"}`), "ws-a")
	if statusA != "started" {
		t.Fatalf("first start: want status started, got %q", statusA)
	}

	assertCapacityRefusal(t, capPost(mux, path, `{"workspace_id":"ws-b"}`), "ws-b")
	if rec := capPost(mux, "/tools/domainmap.analyze-all-status", `{"workspace_id":"ws-b"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("a refused workspace must have no batch to poll: want 404, got %d", rec.Code)
	}

	idA2, statusA2 := decodeAccepted(t, capPost(mux, path, `{"workspace_id":"ws-a"}`), "ws-a")
	if idA2 != idA || statusA2 != "running" {
		t.Fatalf("running must win over capacity: want same id %q + running, got %q %q", idA, idA2, statusA2)
	}

	close(runner.release)
	waitUntil(t, func() bool { v, ok := mgr.Status(idA, ""); return ok && v.Status == dmapp.AnalyzeAllJobDone })

	idB, statusB := decodeAccepted(t, capPost(mux, path, `{"workspace_id":"ws-b"}`), "ws-b")
	if statusB != "started" || idB == "" {
		t.Fatalf("after the cap frees, ws-b must start: got %q %q", idB, statusB)
	}
}

func TestAnalyzeAsync_CapacityScenarioOverHTTP(t *testing.T) {
	base := t.TempDir()
	runner := &blockingRunner{release: make(chan struct{})}
	mgr := dmapp.NewAnalyzeJobManager(runner, capClock{}).WithMaxConcurrent(1)
	h := NewDomainMapAnalyzeJobHandlers(mgr, &fakeWsRepo{dir: base}, base, nil)
	mux := http.NewServeMux()
	h.Register(mux)
	const path = "/tools/domainmap.analyze-async"

	idA, statusA := decodeAccepted(t, capPost(mux, path, `{"workspace_id":"ws-a"}`), "ws-a")
	if statusA != "started" {
		t.Fatalf("first start: want status started, got %q", statusA)
	}

	assertCapacityRefusal(t, capPost(mux, path, `{"workspace_id":"ws-b"}`), "ws-b")

	idA2, statusA2 := decodeAccepted(t, capPost(mux, path, `{"workspace_id":"ws-a"}`), "ws-a")
	if idA2 != idA || statusA2 != "running" {
		t.Fatalf("running must win over capacity: want same id %q + running, got %q %q", idA, idA2, statusA2)
	}

	close(runner.release)
	waitUntil(t, func() bool { v, ok := mgr.Status(idA, ""); return ok && v.Status == dmapp.AnalyzeJobDone })

	if _, st := decodeAccepted(t, capPost(mux, path, `{"workspace_id":"ws-b"}`), "ws-b"); st != "started" {
		t.Fatalf("after the cap frees, ws-b must start: got status %q", st)
	}
}

func TestAsyncStart_UnexpectedErrorIsGeneric500(t *testing.T) {
	base := t.TempDir()
	boom := errors.New("internal detail that must not leak")

	allMux := http.NewServeMux()
	NewDomainMapAnalyzeAllJobHandlers(errAnalyzeAllPort{err: boom}, &fakeWsRepo{dir: base}, base, newCapRootSvc(t, base, "ws-a")).Register(allMux)
	jobMux := http.NewServeMux()
	NewDomainMapAnalyzeJobHandlers(errAnalyzeJobPort{err: boom}, &fakeWsRepo{dir: base}, base, nil).Register(jobMux)

	for name, rec := range map[string]*httptest.ResponseRecorder{
		"analyze-all-async": capPost(allMux, "/tools/domainmap.analyze-all-async", `{"workspace_id":"ws-a"}`),
		"analyze-async":     capPost(jobMux, "/tools/domainmap.analyze-async", `{"workspace_id":"ws-a"}`),
	} {
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("%s: want 500, got %d", name, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "must not leak") {
			t.Errorf("%s: internal error detail leaked: %s", name, rec.Body)
		}
	}
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met within 2s")
}
