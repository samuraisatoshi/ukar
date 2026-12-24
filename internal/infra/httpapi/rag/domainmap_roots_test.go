package raghttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// fakeDomainRootRepo is an in-memory domainmap.DomainRootRepo for handler tests.
type fakeDomainRootRepo struct {
	roots     map[string]domainmap.DomainRoot
	listErr   error // when set, List fails — simulates a genuine repo/DB error
	removeErr error // when set, Remove fails with a non-ErrNotFound error
}

func newFakeDomainRootRepo() *fakeDomainRootRepo {
	return &fakeDomainRootRepo{roots: map[string]domainmap.DomainRoot{}}
}
func (f *fakeDomainRootRepo) key(ws, name string) string { return ws + "|" + name }
func (f *fakeDomainRootRepo) Add(_ context.Context, r domainmap.DomainRoot) error {
	f.roots[f.key(r.WorkspaceID, r.Name)] = r
	return nil
}
func (f *fakeDomainRootRepo) List(_ context.Context, workspaceID string) ([]domainmap.DomainRoot, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]domainmap.DomainRoot, 0)
	for _, r := range f.roots {
		if r.WorkspaceID == workspaceID {
			out = append(out, r)
		}
	}
	return out, nil
}
func (f *fakeDomainRootRepo) Remove(_ context.Context, workspaceID, name string) error {
	if f.removeErr != nil {
		return f.removeErr
	}
	k := f.key(workspaceID, name)
	if _, ok := f.roots[k]; !ok {
		return domainmap.ErrNotFound
	}
	delete(f.roots, k)
	return nil
}

// TestHandleRootsAdd_RepoError_500NotLeaked is the regression test for
// round-1 review Major #2: a genuine repo/DB failure during AddRoot's
// overlap check (List) must surface as a 500 with a GENERIC message, never
// the raw driver/DB error text, in a 400 (which a caller would misread as
// "fix your input" and retry forever).
func TestHandleRootsAdd_RepoError_500NotLeaked(t *testing.T) {
	base := t.TempDir()
	backend := filepath.Join(base, "backend")
	if err := os.Mkdir(backend, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := newFakeDomainRootRepo()
	repo.listErr = errors.New("pgx: connection refused to host db-primary.internal:5432")
	rootSvc := dmapp.NewDomainRootService(repo)
	h := &DomainMapHandlers{analyzeBase: base, rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-add",
		jsonBody(t, map[string]string{"workspace_id": "ws", "name": "backend-go", "path": backend, "language": "go"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("repo error: got status %d, want 500 (body: %s)", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "db-primary.internal") {
		t.Errorf("repo error: response body must not leak driver/DB detail: %s", w.Body)
	}
}

// TestHandleRootsList_RepoError_500NotLeaked mirrors the roots-add fix for
// roots-list (round-2 review Major: the same leak pattern survived in this
// handler after round-1 only fixed handleRootsAdd).
func TestHandleRootsList_RepoError_500NotLeaked(t *testing.T) {
	repo := newFakeDomainRootRepo()
	repo.listErr = errors.New("pgx: connection refused to host db-primary.internal:5432")
	rootSvc := dmapp.NewDomainRootService(repo)
	h := &DomainMapHandlers{rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-list",
		jsonBody(t, map[string]string{"workspace_id": "ws"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("repo error: got status %d, want 500 (body: %s)", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "db-primary.internal") {
		t.Errorf("repo error: response body must not leak driver/DB detail: %s", w.Body)
	}
}

// TestHandleRootsRemove_RepoError_500NotLeaked mirrors the roots-add fix for
// roots-remove (round-2 review Major). A genuine repo error (not
// ErrNotFound) must be a 500 with a generic message.
func TestHandleRootsRemove_RepoError_500NotLeaked(t *testing.T) {
	repo := newFakeDomainRootRepo()
	repo.removeErr = errors.New("pgx: connection refused to host db-primary.internal:5432")
	rootSvc := dmapp.NewDomainRootService(repo)
	h := &DomainMapHandlers{rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-remove",
		jsonBody(t, map[string]string{"workspace_id": "ws", "name": "backend-go"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("repo error: got status %d, want 500 (body: %s)", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "db-primary.internal") {
		t.Errorf("repo error: response body must not leak driver/DB detail: %s", w.Body)
	}
}

// TestHandleRootsRemove_NotFound_404 confirms ErrNotFound still surfaces as
// a 404, and that the body does NOT leak RemoveRoot's wrapped internal
// prefix ("domain_root_service: remove: ...") — round-3 review Major: the
// previous version of this test asserted only the status code, so the
// leak (errors.Is matching the sentinel does not mean err.Error() is safe
// to echo — the wrapper text survives the match) went undetected.
func TestHandleRootsRemove_NotFound_404(t *testing.T) {
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	h := &DomainMapHandlers{rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-remove",
		jsonBody(t, map[string]string{"workspace_id": "ws", "name": "does-not-exist"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("not found: got status %d, want 404 (body: %s)", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "domain_root_service") {
		t.Errorf("response body must not leak the internal layer/method prefix: %s", w.Body)
	}
}

// TestHandleAnalyze_RootName_InheritsRegisteredLanguage proves the
// epic-wide convention (established after a code-review-caught divergence
// between this handler and analyze-all, both of which are "registry-aware"
// views onto the same DomainRoot): root_name=X, called without an explicit
// language, uses the REGISTERED root's Language — the same Language
// analyze-all would use for that same root. An explicit language on the
// request still wins over the registered one.
func TestHandleAnalyze_RootName_InheritsRegisteredLanguage(t *testing.T) {
	base := t.TempDir()
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "backend-go", base, "go"); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}

	az := &fakeAnalyzer{snap: domainmap.Snapshot{ID: "snap-1"}}
	h := &DomainMapHandlers{analyzer: az, analyzeBase: base, rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	// No explicit language: must inherit the registered "go".
	reqByName := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze",
		jsonBody(t, map[string]string{"root_name": "backend-go", "workspace_id": "ws", "mode": "syntax"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, reqByName)
	if w.Code != http.StatusOK {
		t.Fatalf("root_name request status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}
	if got := az.lastOpts.Language; got != "go" {
		t.Errorf("root_name must inherit the registered root's Language when the caller omits it: got %q, want %q", got, "go")
	}

	// Explicit language must still win over the registered one.
	reqByNameLang := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze",
		jsonBody(t, map[string]string{"root_name": "backend-go", "workspace_id": "ws", "mode": "syntax", "language": "python"}))
	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, reqByNameLang)
	if w2.Code != http.StatusOK {
		t.Fatalf("root_name+explicit-language status: got %d, want 200 (body: %s)", w2.Code, w2.Body)
	}
	if got := az.lastOpts.Language; got != "python" {
		t.Errorf("explicit language must win over the registered root's Language: got %q, want %q", got, "python")
	}
}

// TestHandleAnalyze_RootName_MatchesAnalyzeAllScopeKey is the parity test
// the code review specifically called for: root_name=X (no explicit
// language) and analyze-all's target for that same registered root must
// compute the IDENTICAL ScopeKey — both are registry-aware views onto the
// same DomainRoot and must agree, or the same physical root fragments into
// two independent dm_scope_state rows.
func TestHandleAnalyze_RootName_MatchesAnalyzeAllScopeKey(t *testing.T) {
	base := t.TempDir()
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "backend-go", base, "go"); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}

	az := &fakeAnalyzer{snap: domainmap.Snapshot{ID: "snap-1"}}
	h := &DomainMapHandlers{analyzer: az, analyzeBase: base, rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	reqByName := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze",
		jsonBody(t, map[string]string{"root_name": "backend-go", "workspace_id": "ws", "mode": "syntax"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, reqByName)
	if w.Code != http.StatusOK {
		t.Fatalf("root_name request status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}
	keyByName := domainmap.ComputeScopeKey(az.lastOpts.Root, az.lastOpts.Language, az.lastOpts.Mode)

	reqAll := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze-all",
		jsonBody(t, map[string]any{"workspace_id": "ws"}))
	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, reqAll)
	if w2.Code != http.StatusOK {
		t.Fatalf("analyze-all status: got %d, want 200 (body: %s)", w2.Code, w2.Body)
	}
	keyByAll := domainmap.ComputeScopeKey(az.lastOpts.Root, az.lastOpts.Language, az.lastOpts.Mode)

	if keyByName != keyByAll {
		t.Errorf("root_name and analyze-all must compute the SAME ScopeKey for the same registered root: %q vs %q", keyByName, keyByAll)
	}
}

// TestHandleAnalyze_RawRootMatchingRegisteredPath_InheritsLanguage closes
// round 3's finding: a raw root= call (no root_name) that happens to match
// a registered DomainRoot's Path must ALSO inherit that root's Language —
// not just root_name lookups. Otherwise root_name=X and root=<X's path>
// (both reaching the exact same registered root) would diverge, moving the
// bug rather than fixing it.
func TestHandleAnalyze_RawRootMatchingRegisteredPath_InheritsLanguage(t *testing.T) {
	base := t.TempDir()
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "backend-go", base, "go"); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}

	az := &fakeAnalyzer{snap: domainmap.Snapshot{ID: "snap-1"}}
	h := &DomainMapHandlers{analyzer: az, analyzeBase: base, rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze",
		jsonBody(t, map[string]string{"root": base, "workspace_id": "ws", "mode": "syntax"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}
	if got := az.lastOpts.Language; got != "go" {
		t.Errorf("raw root= matching a registered Path must inherit its Language: got %q, want %q", got, "go")
	}
}

// TestHandleAnalyze_WsDirDefault_InheritsRegisteredLanguage closes the other
// half of round 3's finding: the wsDir fallback (no root, no root_name) must
// also consult the registry when wsDir itself is a registered root, or
// analyze-all and the bare default diverge on the SAME physical workspace
// directory.
func TestHandleAnalyze_WsDirDefault_InheritsRegisteredLanguage(t *testing.T) {
	base := t.TempDir()
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "main", base, "go"); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}

	az := &fakeAnalyzer{snap: domainmap.Snapshot{ID: "snap-1"}}
	h := &DomainMapHandlers{analyzer: az, analyzeBase: base, rootSvc: rootSvc, wsRepo: &fakeWsRepo{dir: base}}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze",
		jsonBody(t, map[string]string{"workspace_id": "ws", "mode": "syntax"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}
	if got := az.lastOpts.Language; got != "go" {
		t.Errorf("wsDir default matching a registered Path must inherit its Language: got %q, want %q", got, "go")
	}
}

func TestHandleAnalyze_InvalidModeRejected(t *testing.T) {
	base := t.TempDir()
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	az := &fakeAnalyzer{}
	h := &DomainMapHandlers{analyzer: az, analyzeBase: base, rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze",
		jsonBody(t, map[string]string{"root": base, "workspace_id": "ws", "mode": "bogus"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("invalid mode: got status %d, want 400 (body: %s)", w.Code, w.Body)
	}
	if az.lastOpts.Root != "" {
		t.Errorf("Analyze must NOT be called with an invalid mode; got Root=%q", az.lastOpts.Root)
	}
}

func TestHandleAnalyze_RootName_Unregistered(t *testing.T) {
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	az := &fakeAnalyzer{}
	h := &DomainMapHandlers{analyzer: az, analyzeBase: t.TempDir(), rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze",
		jsonBody(t, map[string]string{"root_name": "does-not-exist", "workspace_id": "ws"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("unregistered root_name: got status %d, want 404", w.Code)
	}
}

func TestHandleRootsAddListRemove(t *testing.T) {
	base := t.TempDir()
	backend := filepath.Join(base, "backend")
	if err := os.Mkdir(backend, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	h := &DomainMapHandlers{analyzeBase: base, rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	addReq := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-add",
		jsonBody(t, map[string]string{"workspace_id": "ws", "name": "backend-go", "path": backend, "language": "go"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, addReq)
	if w.Code != http.StatusOK {
		t.Fatalf("roots-add: got %d, want 200 (body: %s)", w.Code, w.Body)
	}

	listReq := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-list",
		jsonBody(t, map[string]string{"workspace_id": "ws"}))
	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, listReq)
	var listResp rootsListResp
	decodeBody(t, w2, &listResp)
	if len(listResp.Roots) != 1 || listResp.Roots[0].Name != "backend-go" {
		t.Fatalf("roots-list: got %+v, want 1 root named backend-go", listResp.Roots)
	}

	removeReq := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-remove",
		jsonBody(t, map[string]string{"workspace_id": "ws", "name": "backend-go"}))
	w3 := httptest.NewRecorder()
	mux.ServeHTTP(w3, removeReq)
	if w3.Code != http.StatusOK {
		t.Fatalf("roots-remove: got %d, want 200 (body: %s)", w3.Code, w3.Body)
	}

	w4 := httptest.NewRecorder()
	mux.ServeHTTP(w4, httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-list",
		jsonBody(t, map[string]string{"workspace_id": "ws"})))
	var listResp2 rootsListResp
	decodeBody(t, w4, &listResp2)
	if len(listResp2.Roots) != 0 {
		t.Errorf("roots-list after remove: got %+v, want empty", listResp2.Roots)
	}
}
