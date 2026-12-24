package httpapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// CD-CORE-WORKSPACE-FAIL-CLOSED: ukar-core refuses a scoped /tools/ call with no registered workspace, before the handler.
func bindHarness() (http.Handler, *bool, *string, *string) {
	resolve := func(_ context.Context, raw string) (string, bool) { return raw, raw == "WS-A" || raw == "WS-B" }
	called := false
	var seenWS, seenBody string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		seenWS = r.Header.Get(WorkspaceHeaderName)
		b, _ := io.ReadAll(r.Body)
		seenBody = string(b)
		w.WriteHeader(http.StatusOK)
	})
	return BindRequestWorkspace(resolve)(next), &called, &seenWS, &seenBody
}

func TestBindRequestWorkspace_RefusesBeforeTheHandler(t *testing.T) {
	cases := []struct {
		name, path, header, body, want string
	}{
		{"no workspace on a write tool", "/tools/workspace.kb-add", "", `{"problem":"p"}`, "workspace not resolved"},
		{"no workspace on a kanban tool", "/tools/kanban.card-create", "", "", "workspace not resolved"},
		{"header of only spaces", "/tools/workspace.kb-add", "   ", "", "workspace not resolved"},
		{"empty body workspace_id", "/tools/workspace.kb-add", "", `{"workspace_id":"  "}`, "workspace not resolved"},
		{"unknown header id", "/tools/workspace.kb-add", "WS-NOPE", "", "workspace not registered"},
		{"unknown body id", "/tools/workspace.kb-add", "", `{"workspace_id":"WS-NOPE"}`, "workspace not registered"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, called, _, _ := bindHarness()
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			if tc.header != "" {
				req.Header.Set(WorkspaceHeaderName, tc.header)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status %d, want 400; body %s", rec.Code, rec.Body.String())
			}
			if *called {
				t.Fatal("the handler ran for a refused call")
			}
			if !strings.Contains(rec.Body.String(), tc.want) {
				t.Errorf("error %q does not contain %q", rec.Body.String(), tc.want)
			}
		})
	}
}

func TestBindRequestWorkspace_BindsTheBodyOrQueryWorkspace(t *testing.T) {
	t.Run("body workspace_id becomes the header and the body is restored", func(t *testing.T) {
		h, called, ws, body := bindHarness()
		in := `{"workspace_id":"WS-A","problem":"p"}`
		req := httptest.NewRequest(http.MethodPost, "/tools/workspace.kb-add", strings.NewReader(in))
		h.ServeHTTP(httptest.NewRecorder(), req)
		if !*called || *ws != "WS-A" || *body != in {
			t.Fatalf("called=%v ws=%q body=%q, want true WS-A and the original body", *called, *ws, *body)
		}
	})
	t.Run("query workspaceId becomes the header", func(t *testing.T) {
		h, called, ws, _ := bindHarness()
		req := httptest.NewRequest(http.MethodGet, "/tools/context.session-list?workspaceId=WS-B", nil)
		h.ServeHTTP(httptest.NewRecorder(), req)
		if !*called || *ws != "WS-B" {
			t.Fatalf("called=%v ws=%q, want true WS-B", *called, *ws)
		}
	})
	t.Run("a registered header passes and wins over the body", func(t *testing.T) {
		h, called, ws, _ := bindHarness()
		req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.create", strings.NewReader(`{"workspace_id":"WS-B"}`))
		req.Header.Set(WorkspaceHeaderName, "WS-A")
		h.ServeHTTP(httptest.NewRecorder(), req)
		if !*called || *ws != "WS-A" {
			t.Fatalf("called=%v ws=%q, want true WS-A", *called, *ws)
		}
	})
}

func TestBindRequestWorkspace_LetsFreeToolsAndOtherRoutesPass(t *testing.T) {
	for _, path := range []string{"/tools/healthcheck", "/tools/workspace.resolve-path", "/tools/agent.roster-announce",
		"/tools/oracle.consult", "/tools/runbookforge.observe", "/health", "/ui/index.html", "/auth/login"} {
		h, called, ws, _ := bindHarness()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`)))
		if !*called || *ws != "" {
			t.Errorf("%s: called=%v ws=%q, want the handler to run with no workspace", path, *called, *ws)
		}
	}
}

func TestWorkspaceFreeTools_AreExactNames(t *testing.T) {
	for _, n := range WorkspaceFreeToolNames() {
		if strings.ContainsAny(n, "*/ ") || strings.HasSuffix(n, ".") {
			t.Errorf("free tool %q is not an exact tool name", n)
		}
	}
	for _, scoped := range []string{"workspace.kb-add", "workspace.tip-add", "workspace.delete", "agent.spawn", "kanban.card-create", "pty.session-start", "pty.session-read"} {
		if IsWorkspaceFreeTool(scoped) {
			t.Errorf("%s must need a workspace", scoped)
		}
	}
}

func TestBindRequestWorkspace_ImplicitWorkspaceEntityIDs(t *testing.T) {
	t.Run("workspace.update binds id", func(t *testing.T) {
		h, called, ws, _ := bindHarness()
		req := httptest.NewRequest(http.MethodPost, "/tools/workspace.update", strings.NewReader(`{"id":"WS-A","description":"d"}`))
		h.ServeHTTP(httptest.NewRecorder(), req)
		if !*called || *ws != "WS-A" {
			t.Fatalf("called=%v ws=%q, want true WS-A", *called, *ws)
		}
	})
	t.Run("workspace.rename binds oldId", func(t *testing.T) {
		h, called, ws, _ := bindHarness()
		req := httptest.NewRequest(http.MethodPost, "/tools/workspace.rename", strings.NewReader(`{"oldId":"WS-A","newId":"WS-C"}`))
		h.ServeHTTP(httptest.NewRecorder(), req)
		if !*called || *ws != "WS-A" {
			t.Fatalf("called=%v ws=%q, want true WS-A", *called, *ws)
		}
	})
	t.Run("workspace.update rejects unknown id", func(t *testing.T) {
		h, called, _, _ := bindHarness()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/workspace.update", strings.NewReader(`{"id":"WS-NOPE"}`)))
		if rec.Code != http.StatusBadRequest || *called || !strings.Contains(rec.Body.String(), "workspace not registered") {
			t.Fatalf("code=%d called=%v body=%s", rec.Code, *called, rec.Body.String())
		}
	})
	t.Run("non-allowlisted tool ignores id", func(t *testing.T) {
		h, called, _, _ := bindHarness()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/kanban.card-get", strings.NewReader(`{"id":"WS-A"}`)))
		if rec.Code != http.StatusBadRequest || *called || !strings.Contains(rec.Body.String(), "workspace not resolved") {
			t.Fatalf("code=%d called=%v body=%s", rec.Code, *called, rec.Body.String())
		}
	})
}
