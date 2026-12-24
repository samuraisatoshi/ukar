package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestCanonicalizeWorkspaceHeader reproduces CD-UKAR-WS-ID-NORMALIZATION at the
// middleware boundary: every handler behind it (kanban, cardtask, roadmap —
// each with its own effectiveWS copy) must see the stored canonical casing,
// not whatever casing the caller's roster alias or stale UKAR_WORKSPACE_ID env
// var happened to send.
func TestCanonicalizeWorkspaceHeader(t *testing.T) {
	resolve := func(_ context.Context, raw string) (string, bool) {
		if raw == "AGENT-C" {
			return "agent-c", true
		}
		return "", false
	}

	var seen string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get(WorkspaceHeaderName)
		w.WriteHeader(http.StatusOK)
	})
	handler := CanonicalizeWorkspaceHeader(resolve)(next)

	t.Run("rewrites a mis-cased header to the stored canonical casing", func(t *testing.T) {
		seen = ""
		req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.list", nil)
		req.Header.Set(WorkspaceHeaderName, "AGENT-C")
		handler.ServeHTTP(httptest.NewRecorder(), req)
		if seen != "agent-c" {
			t.Errorf("handler saw workspace header %q, want canonical %q", seen, "agent-c")
		}
	})

	t.Run("leaves an unresolvable header untouched (fail-open)", func(t *testing.T) {
		seen = ""
		req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.list", nil)
		req.Header.Set(WorkspaceHeaderName, "NO-SUCH-WORKSPACE")
		handler.ServeHTTP(httptest.NewRecorder(), req)
		if seen != "NO-SUCH-WORKSPACE" {
			t.Errorf("handler saw workspace header %q, want the original unresolved value", seen)
		}
	})

	t.Run("no header, no lookup, no panic", func(t *testing.T) {
		seen = "untouched"
		req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.list", nil)
		handler.ServeHTTP(httptest.NewRecorder(), req)
		if seen != "" {
			t.Errorf("handler saw workspace header %q, want empty (no header sent)", seen)
		}
	})
}
