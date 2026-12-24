// CD-ORACLE-ERROR-CONSULT-T01: coverage for ToolErrorMiddleware.
package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/toolerror"
)

type teFakeWriter struct {
	mu     sync.Mutex
	errors []toolerror.ToolError
}

func (w *teFakeWriter) SaveError(_ context.Context, e toolerror.ToolError) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.errors = append(w.errors, e)
	return nil
}

func (w *teFakeWriter) snapshot() []toolerror.ToolError {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]toolerror.ToolError(nil), w.errors...)
}

// waitForErrors polls up to 1s for the async Recorder goroutine to persist.
func waitForErrors(t *testing.T, w *teFakeWriter, want int) []toolerror.ToolError {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if got := w.snapshot(); len(got) >= want {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
	return w.snapshot()
}

func statusHandler(code int, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		w.Write([]byte(body)) //nolint:errcheck
	})
}

func TestToolErrorMiddleware_CapturesErrorStatuses(t *testing.T) {
	for _, code := range []int{400, 403, 422, 500} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			writer := &teFakeWriter{}
			recorder := toolerror.NewRecorder(writer)
			mw := NewToolErrorMiddleware(statusHandler(code, "boom"), recorder)

			req := httptest.NewRequest(http.MethodPost, "/tools/kanban.epic-complete", nil)
			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, req)

			if rec.Code != code {
				t.Fatalf("response code = %d, want %d (middleware must not alter it)", rec.Code, code)
			}
			if rec.Body.String() != "boom" {
				t.Fatalf("response body = %q, want unchanged %q", rec.Body.String(), "boom")
			}
			got := waitForErrors(t, writer, 1)
			if len(got) != 1 || got[0].ToolName != "kanban.epic-complete" || got[0].StatusCode != code {
				t.Fatalf("recorded errors = %+v, want 1 entry for kanban.epic-complete/%d", got, code)
			}
		})
	}
}

func TestToolErrorMiddleware_SuccessNotRecorded(t *testing.T) {
	writer := &teFakeWriter{}
	recorder := toolerror.NewRecorder(writer)
	mw := NewToolErrorMiddleware(statusHandler(200, "ok"), recorder)

	req := httptest.NewRequest(http.MethodPost, "/tools/kanban.epic-get", nil)
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	time.Sleep(20 * time.Millisecond)
	if got := writer.snapshot(); len(got) != 0 {
		t.Fatalf("recorded errors = %+v, want none for a 200 response", got)
	}
}

func TestToolErrorMiddleware_NonToolsPathIgnored(t *testing.T) {
	writer := &teFakeWriter{}
	recorder := toolerror.NewRecorder(writer)
	mw := NewToolErrorMiddleware(statusHandler(500, "boom"), recorder)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != 500 {
		t.Fatalf("code = %d, want 500 (pass-through)", rec.Code)
	}
	time.Sleep(20 * time.Millisecond)
	if got := writer.snapshot(); len(got) != 0 {
		t.Fatalf("recorded errors = %+v, want none for a non-/tools/ path", got)
	}
}

// identityHandler is a pointer type so it's comparable with == — unlike
// http.HandlerFunc, which panics on comparison ("uncomparable type").
type identityHandler struct{}

func (*identityHandler) ServeHTTP(http.ResponseWriter, *http.Request) {}

// flusherProbeHandler reports via ok whether the ResponseWriter it received
// still satisfies http.Flusher — the exact check every SSE handler under
// /tools/* performs before starting its stream.
func flusherProbeHandler(ok *bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, *ok = w.(http.Flusher)
		w.WriteHeader(http.StatusOK)
	})
}

func TestToolErrorMiddleware_StreamingExemptPathPreservesFlusher(t *testing.T) {
	var gotFlusher bool
	writer := &teFakeWriter{}
	recorder := toolerror.NewRecorder(writer)
	mw := NewToolErrorMiddleware(flusherProbeHandler(&gotFlusher), recorder)

	req := httptest.NewRequest(http.MethodGet, "/tools/agent.receive", nil)
	rec := httptest.NewRecorder() // implements http.Flusher
	mw.ServeHTTP(rec, req)

	if !gotFlusher {
		t.Fatal("agent.receive handler did not receive a Flusher — middleware still wraps the exempt path")
	}
}

func TestToolErrorMiddleware_NonExemptToolsPathLosesFlusher(t *testing.T) {
	var gotFlusher bool
	writer := &teFakeWriter{}
	recorder := toolerror.NewRecorder(writer)
	mw := NewToolErrorMiddleware(flusherProbeHandler(&gotFlusher), recorder)

	req := httptest.NewRequest(http.MethodGet, "/tools/workspace.list", nil)
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if gotFlusher {
		t.Fatal("non-exempt /tools/ path unexpectedly kept Flusher — responseRecorder should still buffer it for error telemetry")
	}
}

func TestNewToolErrorMiddleware_NilRecorder_ReturnsNextUnchanged(t *testing.T) {
	next := &identityHandler{}
	got := NewToolErrorMiddleware(next, nil)
	if got != http.Handler(next) {
		t.Fatalf("nil recorder must return next unchanged (fail-open)")
	}
}
