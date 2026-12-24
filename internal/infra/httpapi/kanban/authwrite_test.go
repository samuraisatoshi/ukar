package kbhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeAuthorizer scripts IsAuthorized by a "requestor->target" key (CD-ORCHOPS-A1).
type fakeAuthorizer struct {
	allow map[string]bool
	err   error
}

func (f fakeAuthorizer) IsAuthorized(_ context.Context, requestor, target string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.allow[requestor+"->"+target], nil
}

// callAuthWrite drives authWrite with the given Authorizer, actor header and body,
// returning the HTTP status and whether the wrapped handler ran.
func callAuthWrite(authz WorkspaceAuthorizer, header, body string) (int, bool) {
	h := &KanbanHandlers{d: KanbanDeps{Authorizer: authz}}
	ran := false
	next := func(w http.ResponseWriter, r *http.Request) {
		ran = true
		w.WriteHeader(http.StatusOK)
	}
	req := httptest.NewRequest(http.MethodPost, "/tools/kanban.card-move", strings.NewReader(body))
	if header != "" {
		req.Header.Set("X-Ukar-Workspace", header)
	}
	rec := httptest.NewRecorder()
	h.authWrite(next)(rec, req)
	return rec.Code, ran
}

// TestAuthWrite_gate proves the cross-workspace write gate: nil disables it; self and
// authorized orchestrator->component pass; a non-member target is 403; an authorizer
// error is 500; the target falls back to the header when the body omits workspace_id.
func TestAuthWrite_gate(t *testing.T) {
	orchGroup := fakeAuthorizer{allow: map[string]bool{"acme-api->BACK-END": true}}

	t.Run("nil authorizer disables the gate", func(t *testing.T) {
		code, ran := callAuthWrite(nil, "acme-api", `{"workspace_id":"BACK-END"}`)
		if !ran || code != http.StatusOK {
			t.Fatalf("nil authorizer must allow, got code=%d ran=%v", code, ran)
		}
	})

	t.Run("self actor==target allowed without authz call", func(t *testing.T) {
		code, ran := callAuthWrite(fakeAuthorizer{allow: map[string]bool{}}, "BACK-END", `{"workspace_id":"BACK-END"}`)
		if !ran || code != http.StatusOK {
			t.Fatalf("self write must be allowed, got code=%d ran=%v", code, ran)
		}
	})

	t.Run("orchestrator to authorized component allowed", func(t *testing.T) {
		code, ran := callAuthWrite(orchGroup, "acme-api", `{"workspace_id":"BACK-END"}`)
		if !ran || code != http.StatusOK {
			t.Fatalf("orchestrator->component must be allowed, got code=%d ran=%v", code, ran)
		}
	})

	t.Run("non-member target forbidden", func(t *testing.T) {
		code, ran := callAuthWrite(orchGroup, "acme-api", `{"workspace_id":"OTHER-GROUP"}`)
		if ran || code != http.StatusForbidden {
			t.Fatalf("non-member write must be 403 and not run, got code=%d ran=%v", code, ran)
		}
	})

	t.Run("target falls back to header when body omits workspace_id", func(t *testing.T) {
		code, ran := callAuthWrite(fakeAuthorizer{allow: map[string]bool{}}, "BACK-END", `{"id":"CD-1"}`)
		if !ran || code != http.StatusOK {
			t.Fatalf("header-only target (self) must be allowed, got code=%d ran=%v", code, ran)
		}
	})

	t.Run("authorizer error is 500", func(t *testing.T) {
		code, ran := callAuthWrite(fakeAuthorizer{err: context.DeadlineExceeded}, "acme-api", `{"workspace_id":"BACK-END"}`)
		if ran || code != http.StatusInternalServerError {
			t.Fatalf("authorizer error must be 500 and not run, got code=%d ran=%v", code, ran)
		}
	})

	// CD-UKAR-WS-ID-NORMALIZATION: a roster-derived identity in different case
	// than the request's own target must still be treated as a same-workspace
	// write (no authorizer call, no 403) — reproduces the Agent-C report.
	t.Run("self write allowed despite differing case (no authz call)", func(t *testing.T) {
		code, ran := callAuthWrite(fakeAuthorizer{allow: map[string]bool{}}, "AGENT-C", `{"workspace_id":"agent-c"}`)
		if !ran || code != http.StatusOK {
			t.Fatalf("case-differing self write must be allowed, got code=%d ran=%v", code, ran)
		}
	})

	// Case-insensitivity must not widen the gate: two genuinely distinct
	// workspaces are still 403 even when their casing happens to vary.
	t.Run("non-member target forbidden despite case variation", func(t *testing.T) {
		code, ran := callAuthWrite(orchGroup, "acme-api", `{"workspace_id":"OTHER-GROUP"}`)
		if ran || code != http.StatusForbidden {
			t.Fatalf("non-member write must stay 403 regardless of casing, got code=%d ran=%v", code, ran)
		}
	})
}
