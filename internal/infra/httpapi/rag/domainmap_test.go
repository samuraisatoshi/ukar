package raghttp

// domainmap_test.go uses the internal package (not httpapi_test) so it can
// implement the unexported handler interfaces directly with fakes.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ---------------------------------------------------------------------------
// Fake implementations of the handler interfaces
// ---------------------------------------------------------------------------

// fakeAnalyzer is a testable domainmapAnalyzer. lastOpts records the opts of
// the most recent Analyze call, so tests can assert what handleAnalyze
// resolved (root_name → Root/Language) before delegating.
type fakeAnalyzer struct {
	snap     domainmap.Snapshot
	err      error
	lastOpts domainmap.ExtractOptions
}

func (f *fakeAnalyzer) Analyze(_ *http.Request, opts domainmap.ExtractOptions) (domainmap.Snapshot, error) {
	f.lastOpts = opts
	return f.snap, f.err
}

// fakeQuerier is a testable domainmapQuerier.
type fakeQuerier struct {
	entities []domainmap.CodeEntity
	entity   domainmap.CodeEntity
	results  []dmapp.ScoredEntity
	err      error
}

func (f *fakeQuerier) List(_ *http.Request, _ string) ([]domainmap.CodeEntity, error) {
	return f.entities, f.err
}
func (f *fakeQuerier) WhereIs(_ *http.Request, _, _ string) (domainmap.CodeEntity, error) {
	return f.entity, f.err
}
func (f *fakeQuerier) SemanticSearch(_ *http.Request, _, _ string, _ int) ([]dmapp.ScoredEntity, error) {
	return f.results, f.err
}

// fakeImpacter is a testable domainmapImpacter.
type fakeImpacter struct {
	impacted []string
	err      error
}

func (f *fakeImpacter) Impact(_ *http.Request, _, _ string, _ []domainmap.RelationKind, _ int) ([]string, error) {
	return f.impacted, f.err
}

// fakeViewRepo is a testable domainmap.ViewRepo.
type fakeViewRepo struct {
	view domainmap.DomainView
	err  error
}

func (f *fakeViewRepo) Get(_ context.Context, _, _ string) (domainmap.DomainView, error) {
	return f.view, f.err
}
func (f *fakeViewRepo) List(_ context.Context, _ string) ([]domainmap.DomainView, error) {
	return nil, nil
}
func (f *fakeViewRepo) Save(_ context.Context, _ domainmap.DomainView) error {
	return nil
}
func (f *fakeViewRepo) Delete(_ context.Context, _, _ string) error { return nil }

// fakeEntityQuerier is a testable domainmap.EntityQuerier.
type fakeEntityQuerier struct {
	entities []domainmap.CodeEntity
	err      error
}

func (f *fakeEntityQuerier) Query(_ context.Context, _, _ string) ([]domainmap.CodeEntity, error) {
	return f.entities, f.err
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

// decodeBody JSON-decodes the recorder body into dst.
func decodeBody(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.NewDecoder(w.Body).Decode(dst); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, w.Body.String())
	}
}

func mkEntity(fqn string) domainmap.CodeEntity {
	e, _ := domainmap.NewCodeEntity(fqn, domainmap.EntityKindFunc, fqn, "pkg", "f.go", 1, "ws", "", nil)
	return e
}

func buildHandlers(az *fakeAnalyzer, qr *fakeQuerier, im *fakeImpacter, vr *fakeViewRepo, eq *fakeEntityQuerier) *DomainMapHandlers {
	// Non-analyze tests pass an empty base; analyze is exercised with a real
	// in-base root in TestHandleAnalyze_HappyPath.
	return NewTestHandlers(az, qr, im, vr, eq, "")
}

// ---------------------------------------------------------------------------
// analyze
// ---------------------------------------------------------------------------

func TestHandleAnalyze_HappyPath(t *testing.T) {
	snap := domainmap.Snapshot{ID: "snap-1", WorkspaceID: "ws", EntityCount: 3}
	// analyze now confines Root to an allowed base, so use a real in-base dir.
	base := t.TempDir()
	h := NewTestHandlers(&fakeAnalyzer{snap: snap}, &fakeQuerier{}, &fakeImpacter{}, &fakeViewRepo{}, &fakeEntityQuerier{}, base)

	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze",
		jsonBody(t, map[string]string{"root": base, "workspace_id": "ws", "mode": "syntax"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}
	var got domainmap.Snapshot
	decodeBody(t, w, &got)
	if got.ID != "snap-1" {
		t.Errorf("snapshot ID: got %q, want %q", got.ID, "snap-1")
	}
}

func TestHandleAnalyze_MissingFields(t *testing.T) {
	h := buildHandlers(&fakeAnalyzer{}, &fakeQuerier{}, &fakeImpacter{}, &fakeViewRepo{}, &fakeEntityQuerier{})
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze",
		jsonBody(t, map[string]string{"mode": "syntax"})) // missing workspace_id + root
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400", w.Code)
	}
}

// ---------------------------------------------------------------------------
// entity-list
// ---------------------------------------------------------------------------

func TestHandleEntityList_HappyPath(t *testing.T) {
	entities := []domainmap.CodeEntity{mkEntity("pkg.A"), mkEntity("pkg.B")}
	h := buildHandlers(&fakeAnalyzer{}, &fakeQuerier{entities: entities}, &fakeImpacter{}, &fakeViewRepo{}, &fakeEntityQuerier{})

	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.entity-list",
		jsonBody(t, map[string]string{"workspace_id": "ws"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	var got struct {
		Count int `json:"count"`
		Items []struct {
			FQN  string `json:"fqn"`
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"items"`
	}
	decodeBody(t, w, &got)
	if got.Count != 2 {
		t.Errorf("count: want 2, got %d", got.Count)
	}
	if len(got.Items) != 2 {
		t.Errorf("items: want 2, got %d", len(got.Items))
	}
}

func TestHandleEntityList_ErrNotFound(t *testing.T) {
	h := buildHandlers(&fakeAnalyzer{}, &fakeQuerier{err: domainmap.ErrNotFound}, &fakeImpacter{}, &fakeViewRepo{}, &fakeEntityQuerier{})
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.entity-list",
		jsonBody(t, map[string]string{"workspace_id": "ws"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", w.Code)
	}
}

// ---------------------------------------------------------------------------
// where-is
// ---------------------------------------------------------------------------

func TestHandleWhereIs_HappyPath(t *testing.T) {
	e := mkEntity("pkg.Svc")
	h := buildHandlers(&fakeAnalyzer{}, &fakeQuerier{entity: e}, &fakeImpacter{}, &fakeViewRepo{}, &fakeEntityQuerier{})
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.where-is",
		jsonBody(t, map[string]string{"workspace_id": "ws", "fqn": "pkg.Svc"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	var got domainmap.CodeEntity
	decodeBody(t, w, &got)
	if got.FQN != "pkg.Svc" {
		t.Errorf("FQN: got %q, want pkg.Svc", got.FQN)
	}
}

func TestHandleWhereIs_ErrNotFound(t *testing.T) {
	h := buildHandlers(&fakeAnalyzer{}, &fakeQuerier{err: domainmap.ErrNotFound}, &fakeImpacter{}, &fakeViewRepo{}, &fakeEntityQuerier{})
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.where-is",
		jsonBody(t, map[string]string{"workspace_id": "ws", "fqn": "missing.FQN"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", w.Code)
	}
}

// ---------------------------------------------------------------------------
// query (semantic search)
// ---------------------------------------------------------------------------

func TestHandleQuery_HappyPath(t *testing.T) {
	results := []dmapp.ScoredEntity{
		{Entity: mkEntity("pkg.Handler"), Score: 0.95},
	}
	h := buildHandlers(&fakeAnalyzer{}, &fakeQuerier{results: results}, &fakeImpacter{}, &fakeViewRepo{}, &fakeEntityQuerier{})
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.query",
		jsonBody(t, map[string]any{"workspace_id": "ws", "query": "handler", "k": 5}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	var got struct {
		Results []struct {
			Entity domainmap.CodeEntity `json:"entity"`
			Score  float32              `json:"score"`
		} `json:"results"`
	}
	decodeBody(t, w, &got)
	if len(got.Results) != 1 {
		t.Errorf("results: want 1, got %d", len(got.Results))
	}
}

func TestHandleQuery_ErrTypeCheckRequired(t *testing.T) {
	h := buildHandlers(&fakeAnalyzer{}, &fakeQuerier{err: domainmap.ErrTypeCheckRequired}, &fakeImpacter{}, &fakeViewRepo{}, &fakeEntityQuerier{})
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.query",
		jsonBody(t, map[string]any{"workspace_id": "ws", "query": "q", "k": 3}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Errorf("status: got %d, want 409", w.Code)
	}
}

// ---------------------------------------------------------------------------
// impact
// ---------------------------------------------------------------------------

func TestHandleImpact_HappyPath(t *testing.T) {
	h := buildHandlers(&fakeAnalyzer{}, &fakeQuerier{}, &fakeImpacter{impacted: []string{"pkg.A", "pkg.B"}}, &fakeViewRepo{}, &fakeEntityQuerier{})
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.impact",
		jsonBody(t, map[string]any{"workspace_id": "ws", "fqn": "pkg.Svc", "max_depth": 5}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	var got struct {
		Impacted []string `json:"impacted"`
	}
	decodeBody(t, w, &got)
	if len(got.Impacted) != 2 {
		t.Errorf("impacted: want 2, got %d", len(got.Impacted))
	}
}

func TestHandleImpact_ErrNotFound(t *testing.T) {
	h := buildHandlers(&fakeAnalyzer{}, &fakeQuerier{}, &fakeImpacter{err: domainmap.ErrNotFound}, &fakeViewRepo{}, &fakeEntityQuerier{})
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.impact",
		jsonBody(t, map[string]any{"workspace_id": "ws", "fqn": "missing.FQN"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", w.Code)
	}
}

// ---------------------------------------------------------------------------
// view
// ---------------------------------------------------------------------------

func TestHandleView_HappyPath(t *testing.T) {
	view := domainmap.DomainView{Name: "my-view", Query: "kind:interface", WorkspaceID: "ws"}
	entities := []domainmap.CodeEntity{mkEntity("pkg.Repo")}
	h := buildHandlers(&fakeAnalyzer{}, &fakeQuerier{}, &fakeImpacter{},
		&fakeViewRepo{view: view},
		&fakeEntityQuerier{entities: entities})
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.view",
		jsonBody(t, map[string]string{"workspace_id": "ws", "name": "my-view"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d (body: %s)", w.Code, w.Body)
	}
	var got struct {
		Count int `json:"count"`
		Items []struct {
			FQN  string `json:"fqn"`
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"items"`
	}
	decodeBody(t, w, &got)
	if got.Count != 1 {
		t.Errorf("count: want 1, got %d", got.Count)
	}
	if len(got.Items) != 1 {
		t.Errorf("items: want 1, got %d", len(got.Items))
	}
}

func TestHandleView_ErrNotFound(t *testing.T) {
	h := buildHandlers(&fakeAnalyzer{}, &fakeQuerier{}, &fakeImpacter{},
		&fakeViewRepo{err: domainmap.ErrNotFound},
		&fakeEntityQuerier{})
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.view",
		jsonBody(t, map[string]string{"workspace_id": "ws", "name": "missing-view"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", w.Code)
	}
}

// ---------------------------------------------------------------------------
// Error body structure
// ---------------------------------------------------------------------------

func TestErrorResponse_HasErrorKey(t *testing.T) {
	h := buildHandlers(&fakeAnalyzer{}, &fakeQuerier{err: domainmap.ErrNotFound}, &fakeImpacter{}, &fakeViewRepo{}, &fakeEntityQuerier{})
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.entity-list",
		jsonBody(t, map[string]string{"workspace_id": "ws"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	var body map[string]string
	decodeBody(t, w, &body)
	if _, ok := body["error"]; !ok {
		t.Error("error response must contain 'error' key")
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func jsonBody(t *testing.T, v any) *bytes.Reader {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return bytes.NewReader(b)
}
