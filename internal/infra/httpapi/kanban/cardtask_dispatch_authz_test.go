package kbhttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

// fakeCTRepo is a no-op CardTaskRepository whose Get always fails, so a dispatch
// that reaches provisioning terminates with a non-403 error — enough to observe
// that the authz gate let the request through and which workspace it routed to.
type fakeCTRepo struct{}

func (fakeCTRepo) Save(context.Context, domain.CardTask) error   { return nil }
func (fakeCTRepo) Update(context.Context, domain.CardTask) error { return nil }
func (fakeCTRepo) Get(context.Context, string) (domain.CardTask, error) {
	return domain.CardTask{}, errors.New("task not found (test)")
}
func (fakeCTRepo) ListByCard(context.Context, string) ([]domain.CardTask, error) { return nil, nil }
func (fakeCTRepo) ListByStatus(context.Context, domain.TaskStatus) ([]domain.CardTask, error) {
	return nil, nil
}
func (fakeCTRepo) Delete(context.Context, string) error                          { return nil }
func (fakeCTRepo) AllValidated(context.Context, string) (bool, error)            { return false, nil }

// callDispatch drives handleDispatch with the given authorizer, actor header and
// body, and reports the HTTP status plus the workspace repoFor was invoked with
// ("" when the gate short-circuited before provisioning).
func callDispatch(t *testing.T, authz WorkspaceAuthorizer, header, body string) (int, string) {
	t.Helper()
	// wsRepo=nil + REPO_ROOT set → resolveRepoRootFor succeeds deterministically
	// without touching Postgres or git, so the test isolates the authz decision.
	t.Setenv("REPO_ROOT", t.TempDir())

	routedTo := ""
	repoFor := func(ws string) domain.CardTaskRepository {
		routedTo = ws
		return fakeCTRepo{}
	}
	h := NewCardTaskDispatchHandlers(repoFor, nil).WithAuthorizer(authz)

	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.dispatch", strings.NewReader(body))
	if header != "" {
		req.Header.Set("X-Ukar-Workspace", header)
	}
	rec := httptest.NewRecorder()
	h.handleDispatch(rec, req)
	return rec.Code, routedTo
}

// TestDispatch_targetAuthzGate proves CD-ORCHOPS-B2: a dispatch may target a
// workspace other than the caller's only when the group authorizer allows it, the
// worktree is provisioned from the TARGET (repoFor routed to the target), a
// non-member target is 403 (never provisioned), and a nil authorizer preserves the
// legacy behavior.
func TestDispatch_targetAuthzGate(t *testing.T) {
	orchGroup := fakeAuthorizer{allow: map[string]bool{"acme-api->BACK-END": true}}

	t.Run("non-member target is 403 and never provisioned", func(t *testing.T) {
		code, routed := callDispatch(t, orchGroup, "acme-api", `{"id":"CD-1-T1","workspace_id":"OTHER-GROUP"}`)
		if code != http.StatusForbidden {
			t.Fatalf("cross-group dispatch must be 403, got %d", code)
		}
		if routed != "" {
			t.Fatalf("denied dispatch must not provision, but repoFor routed to %q", routed)
		}
	})

	t.Run("authorizer error is 500 and never provisioned", func(t *testing.T) {
		code, routed := callDispatch(t, fakeAuthorizer{err: context.DeadlineExceeded}, "acme-api", `{"id":"CD-1-T1","workspace_id":"BACK-END"}`)
		if code != http.StatusInternalServerError {
			t.Fatalf("authorizer error must be 500, got %d", code)
		}
		if routed != "" {
			t.Fatalf("errored dispatch must not provision, but repoFor routed to %q", routed)
		}
	})

	t.Run("authorized component: provisioned from the TARGET", func(t *testing.T) {
		code, routed := callDispatch(t, orchGroup, "acme-api", `{"id":"CD-1-T1","workspace_id":"BACK-END"}`)
		if code == http.StatusForbidden {
			t.Fatalf("authorized orchestrator->component must pass the gate, got 403")
		}
		if routed != "BACK-END" {
			t.Fatalf("worktree must be provisioned from the TARGET; repoFor routed to %q, want BACK-END", routed)
		}
	})

	t.Run("self target skips the gate and routes to the caller", func(t *testing.T) {
		code, routed := callDispatch(t, fakeAuthorizer{allow: map[string]bool{}}, "BACK-END", `{"id":"CD-1-T1"}`)
		if code == http.StatusForbidden {
			t.Fatalf("self dispatch must not be gated, got 403")
		}
		if routed != "BACK-END" {
			t.Fatalf("self dispatch must route to the caller; repoFor routed to %q, want BACK-END", routed)
		}
	})

	t.Run("nil authorizer preserves legacy behavior", func(t *testing.T) {
		code, routed := callDispatch(t, nil, "acme-api", `{"id":"CD-1-T1","workspace_id":"BACK-END"}`)
		if code == http.StatusForbidden {
			t.Fatalf("nil authorizer must disable the gate, got 403")
		}
		if routed != "BACK-END" {
			t.Fatalf("nil authorizer must still honor the target; repoFor routed to %q, want BACK-END", routed)
		}
	})
}
