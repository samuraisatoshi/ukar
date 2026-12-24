package raghttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// fakeWsRepo is a minimal wsdomain.WorkspaceRepository stub — only FindByID
// is exercised by handleAnalyzeAll's workspace-directory fallback.
type fakeWsRepo struct{ dir string }

func (f *fakeWsRepo) FindByID(_ context.Context, _ string) (*wsdomain.Workspace, error) {
	return &wsdomain.Workspace{Directory: f.dir}, nil
}
func (f *fakeWsRepo) FindByDirectory(_ context.Context, _ string) (*wsdomain.Workspace, error) {
	return nil, nil
}
func (f *fakeWsRepo) FindByDirectoryPrefix(_ context.Context, _ string) (*wsdomain.Workspace, error) {
	return nil, nil
}
func (f *fakeWsRepo) List(_ context.Context, _ string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}
func (f *fakeWsRepo) Save(_ context.Context, _ *wsdomain.Workspace) error { return nil }
func (f *fakeWsRepo) Delete(_ context.Context, _ string) error            { return nil }
func (f *fakeWsRepo) DeleteChecked(_ context.Context, _ string, _ bool) (map[string]int, error) {
	return nil, nil
}
func (f *fakeWsRepo) Search(_ context.Context, _ string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}
func (f *fakeWsRepo) FindGroupMembers(_ context.Context, _ string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}

func TestHandleAnalyzeAll_OneFailureDoesNotAbortTheRest(t *testing.T) {
	base := t.TempDir()
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "good-root", base, "go"); err != nil {
		t.Fatalf("AddRoot good: %v", err)
	}
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "bad-root", "/definitely/outside/the/base", ""); err != nil {
		t.Fatalf("AddRoot bad: %v", err)
	}

	az := &fakeAnalyzer{snap: domainmap.Snapshot{ID: "snap-1", EntityCount: 3, RelationCount: 1}}
	h := &DomainMapHandlers{analyzer: az, analyzeBase: base, rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze-all",
		jsonBody(t, map[string]any{"workspace_id": "ws"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}

	var resp analyzeAllResp
	decodeBody(t, w, &resp)
	if len(resp.Results) != 2 {
		t.Fatalf("expected 2 results (one per registered root), got %d: %+v", len(resp.Results), resp.Results)
	}

	byName := map[string]analyzeAllItemResp{}
	for _, r := range resp.Results {
		byName[r.Name] = r
	}
	good, ok := byName["good-root"]
	if !ok || good.Status != "ok" || good.EntityCount != 3 {
		t.Errorf("good-root: expected status=ok entity_count=3, got %+v", good)
	}
	bad, ok := byName["bad-root"]
	if !ok || bad.Status != "error" || bad.Error == "" {
		t.Errorf("bad-root: expected status=error with a message, got %+v", bad)
	}
}

func TestHandleAnalyzeAll_ConfineRootAppliedPerTarget(t *testing.T) {
	base := t.TempDir()
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "escapee", "/etc", ""); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}

	az := &fakeAnalyzer{snap: domainmap.Snapshot{ID: "snap-1"}}
	h := &DomainMapHandlers{analyzer: az, analyzeBase: base, rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze-all",
		jsonBody(t, map[string]any{"workspace_id": "ws"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	var resp analyzeAllResp
	decodeBody(t, w, &resp)
	if len(resp.Results) != 1 || resp.Results[0].Status != "error" {
		t.Fatalf("root outside analyzeBase must be rejected via confineRoot, got %+v", resp.Results)
	}
	if az.lastOpts.Root != "" {
		t.Errorf("Analyze must NOT be called for an out-of-base target; got Root=%q", az.lastOpts.Root)
	}
}

func TestHandleAnalyzeAll_MultipleRootsSurviveEachOther(t *testing.T) {
	// Regression scenario reused from cards 2/3: two roots analyzed via
	// analyze-all must not prune each other's entities (each gets its own
	// ScopeKey computed from its own resolved Root/Language/Mode).
	base := t.TempDir()
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "backend-go", base, "go"); err != nil {
		t.Fatalf("AddRoot backend: %v", err)
	}
	frontendDir := t.TempDir()
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "frontend-ts", frontendDir, "typescript"); err != nil {
		t.Fatalf("AddRoot frontend: %v", err)
	}

	var seenRoots []string
	az := &recordingAllRootsAnalyzer{snap: domainmap.Snapshot{ID: "snap-1"}, seen: &seenRoots}
	h := &DomainMapHandlers{analyzer: az, analyzeBase: "/", rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze-all",
		jsonBody(t, map[string]any{"workspace_id": "ws"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	var resp analyzeAllResp
	decodeBody(t, w, &resp)
	for _, r := range resp.Results {
		if r.Status != "ok" {
			t.Errorf("target %q: expected ok, got %+v", r.Name, r)
		}
	}
	if len(seenRoots) != 2 {
		t.Fatalf("Analyze must be called once per registered root, got %d calls: %v", len(seenRoots), seenRoots)
	}
	if seenRoots[0] == seenRoots[1] {
		t.Errorf("each root must be analyzed with its OWN resolved path, got the same path twice: %v", seenRoots)
	}
}

// recordingAllRootsAnalyzer records every Root it was called with, proving
// analyze-all invokes Analyze once per target rather than collapsing them.
type recordingAllRootsAnalyzer struct {
	snap domainmap.Snapshot
	seen *[]string
}

func (f *recordingAllRootsAnalyzer) Analyze(_ *http.Request, opts domainmap.ExtractOptions) (domainmap.Snapshot, error) {
	*f.seen = append(*f.seen, opts.Root)
	return f.snap, nil
}

func TestHandleAnalyzeAll_InvalidModeRejected(t *testing.T) {
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	az := &fakeAnalyzer{}
	h := &DomainMapHandlers{analyzer: az, rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze-all",
		jsonBody(t, map[string]any{"workspace_id": "ws", "modes": []string{"bogus"}}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("invalid mode: got status %d, want 400 (body: %s)", w.Code, w.Body)
	}
	if az.lastOpts.Root != "" {
		t.Errorf("Analyze must NOT be called when any requested mode is invalid; got Root=%q", az.lastOpts.Root)
	}
}

func TestHandleAnalyzeAll_NoRootsRegistered_FallsBackToWorkspaceDirectory(t *testing.T) {
	base := t.TempDir()
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	az := &fakeAnalyzer{snap: domainmap.Snapshot{ID: "snap-1", EntityCount: 5}}
	h := &DomainMapHandlers{analyzer: az, analyzeBase: base, rootSvc: rootSvc, wsRepo: &fakeWsRepo{dir: base}}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze-all",
		jsonBody(t, map[string]any{"workspace_id": "ws"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}

	var resp analyzeAllResp
	decodeBody(t, w, &resp)
	if len(resp.Results) != 1 || resp.Results[0].Status != "ok" {
		t.Fatalf("expected 1 ok result falling back to workspace directory, got %+v", resp.Results)
	}
	if az.lastOpts.Language != "" {
		t.Errorf("workspace-directory fallback must use Language=\"\" (parity with a bare handleAnalyze call), got %q", az.lastOpts.Language)
	}
}
