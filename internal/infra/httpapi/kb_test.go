package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ---------------------------------------------------------------------------
// fakeKBSvc — in-memory test double satisfying httpapi.KBSvc
// ---------------------------------------------------------------------------

type fakeKBSvc struct {
	addFn         func(ctx context.Context, e kb.KBEntry) (kb.KBEntry, error)
	publishFn     func(ctx context.Context, id string) (kb.KBEntry, error)
	deprecateFn   func(ctx context.Context, id string) error
	getFn         func(ctx context.Context, id string) (kb.KBEntry, error)
	listFn        func(ctx context.Context, workspaceID string, status kb.KBStatus, tags []string) ([]kb.KBEntry, error)
	updateFn      func(ctx context.Context, id string, problem string, failedApproaches []kb.Approach, solution, solutionContext, rationale string, tags []string) error
	deleteFn      func(ctx context.Context, id string) error
	searchFn      func(ctx context.Context, workspaceID, query string, k int, tags []string) ([]kb.KBEntry, error)
	sessionLoadFn func(ctx context.Context, workspaceID string, k int) (string, error)
}

func (f *fakeKBSvc) Add(ctx context.Context, e kb.KBEntry) (kb.KBEntry, error) {
	return f.addFn(ctx, e)
}

func (f *fakeKBSvc) Publish(ctx context.Context, id string) (kb.KBEntry, error) {
	return f.publishFn(ctx, id)
}

func (f *fakeKBSvc) Deprecate(ctx context.Context, id string) error {
	return f.deprecateFn(ctx, id)
}

func (f *fakeKBSvc) Get(ctx context.Context, id string) (kb.KBEntry, error) {
	return f.getFn(ctx, id)
}

func (f *fakeKBSvc) List(ctx context.Context, workspaceID string, status kb.KBStatus, tags []string) ([]kb.KBEntry, error) {
	return f.listFn(ctx, workspaceID, status, tags)
}

func (f *fakeKBSvc) Update(ctx context.Context, id string, problem string, failedApproaches []kb.Approach, solution, solutionContext, rationale string, tags []string) error {
	return f.updateFn(ctx, id, problem, failedApproaches, solution, solutionContext, rationale, tags)
}

func (f *fakeKBSvc) Delete(ctx context.Context, id string) error {
	return f.deleteFn(ctx, id)
}

func (f *fakeKBSvc) Search(ctx context.Context, workspaceID, query string, k int, tags []string) ([]kb.KBEntry, error) {
	return f.searchFn(ctx, workspaceID, query, k, tags)
}

func (f *fakeKBSvc) SessionLoad(ctx context.Context, workspaceID string, k int) (string, error) {
	return f.sessionLoadFn(ctx, workspaceID, k)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func newKBServer(svc httpapi.KBSvc) *httptest.Server {
	mux := http.NewServeMux()
	httpapi.NewKBHandlers(httpapi.KBDeps{Svc: svc}).Register(mux)
	return httptest.NewServer(mux)
}

func postKB(t *testing.T, srv *httptest.Server, path string, body any) *http.Response {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	resp, err := http.Post(srv.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return resp
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestKBAddHappyPath(t *testing.T) {
	svc := &fakeKBSvc{
		addFn: func(_ context.Context, e kb.KBEntry) (kb.KBEntry, error) {
			e.ID = "kb-001"
			e.Status = kb.KBDraft
			return e, nil
		},
	}
	srv := newKBServer(svc)
	defer srv.Close()

	resp := postKB(t, srv, "/tools/workspace.kb-add", map[string]any{
		"workspace_id": "ws-1",
		"problem":      "service panics on nil pointer",
		"solution":     "add nil check before dereferencing",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["id"] != "kb-001" {
		t.Errorf("want id=kb-001, got %q", body["id"])
	}
	if body["status"] != "draft" {
		t.Errorf("want status=draft, got %q", body["status"])
	}
}

func TestKBPublishHappyPath(t *testing.T) {
	svc := &fakeKBSvc{
		publishFn: func(_ context.Context, id string) (kb.KBEntry, error) {
			return kb.KBEntry{ID: id, Status: kb.KBPublished}, nil
		},
	}
	srv := newKBServer(svc)
	defer srv.Close()

	resp := postKB(t, srv, "/tools/workspace.kb-publish", map[string]string{
		"kb_id": "kb-001",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["id"] != "kb-001" {
		t.Errorf("want id=kb-001, got %v", body["id"])
	}
	if body["status"] != "published" {
		t.Errorf("want status=published, got %v", body["status"])
	}
	if ragDocs, ok := body["rag_docs_indexed"].(float64); !ok || ragDocs != 2 {
		t.Errorf("want rag_docs_indexed=2, got %v", body["rag_docs_indexed"])
	}
}

func TestKBSessionLoadHappyPath(t *testing.T) {
	svc := &fakeKBSvc{
		sessionLoadFn: func(_ context.Context, workspaceID string, k int) (string, error) {
			return "## Workspace KB\n### problem\n**Solution:** solution\n", nil
		},
		listFn: func(_ context.Context, workspaceID string, status kb.KBStatus, tags []string) ([]kb.KBEntry, error) {
			return []kb.KBEntry{
				{ID: "kb-001", Status: kb.KBPublished},
				{ID: "kb-002", Status: kb.KBPublished},
			}, nil
		},
	}
	srv := newKBServer(svc)
	defer srv.Close()

	resp := postKB(t, srv, "/tools/workspace.kb-session-load", map[string]any{
		"workspace_id": "ws-1",
		"k":            5,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["context_block"] == "" {
		t.Error("want non-empty context_block")
	}
	count, ok := body["count"].(float64)
	if !ok || count == 0 {
		t.Errorf("want count > 0, got %v", body["count"])
	}
}

func TestKBPublishInvalidTransition(t *testing.T) {
	svc := &fakeKBSvc{
		publishFn: func(_ context.Context, _ string) (kb.KBEntry, error) {
			return kb.KBEntry{}, kb.ErrInvalidTransition
		},
	}
	srv := newKBServer(svc)
	defer srv.Close()

	resp := postKB(t, srv, "/tools/workspace.kb-publish", map[string]string{
		"kb_id": "kb-already-published",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d", resp.StatusCode)
	}
}

func TestKBUpdatePublishedReject(t *testing.T) {
	svc := &fakeKBSvc{
		// handleKBUpdate merges onto the current entry (Get before Update) so
		// omitted fields are preserved on partial updates — Get must be wired
		// even though this test only cares about Update's rejection.
		getFn: func(_ context.Context, id string) (kb.KBEntry, error) {
			return kb.KBEntry{ID: id, Status: kb.KBPublished}, nil
		},
		updateFn: func(_ context.Context, _ string, _ string, _ []kb.Approach, _, _, _ string, _ []string) error {
			return kb.ErrCannotUpdatePublished
		},
	}
	srv := newKBServer(svc)
	defer srv.Close()

	resp := postKB(t, srv, "/tools/workspace.kb-update", map[string]any{
		"kb_id":    "kb-published",
		"problem":  "changed problem",
		"solution": "changed solution",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d", resp.StatusCode)
	}
}
