package raghttp

// domainmap_roots_confinement_test.go — CD-DOMAINMAP-ROOTS-HARDENING
// confinement regression tests for handleRootsAdd, split out of
// domainmap_roots_test.go to stay under the 550-LOC guardrail.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
)

// TestHandleRootsAdd_NonexistentPathRejected is the regression test for
// CD-DOMAINMAP-ROOTS-HARDENING achado #2: registering a path that doesn't
// exist on disk must be rejected up front — a registered DomainRoot whose
// Path 404s is later consumable by any handler that trusts the registry
// without re-validating (e.g. handleGenerateIgnoreFile, achado #3), so the
// existence check belongs here, not downstream.
func TestHandleRootsAdd_NonexistentPathRejected(t *testing.T) {
	base := t.TempDir()
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	h := &DomainMapHandlers{analyzeBase: base, rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-add",
		jsonBody(t, map[string]string{"workspace_id": "ws", "name": "ghost", "path": filepath.Join(base, "does-not-exist"), "language": "go"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("nonexistent path: got status %d, want 400 (body: %s)", w.Code, w.Body)
	}
	listReq := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-list",
		jsonBody(t, map[string]string{"workspace_id": "ws"}))
	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, listReq)
	var listResp rootsListResp
	decodeBody(t, w2, &listResp)
	if len(listResp.Roots) != 0 {
		t.Errorf("rejected registration must not persist: got %+v", listResp.Roots)
	}
}

// TestHandleRootsAdd_OutOfBaseRejectedEvenWithWsDirFallback proves the
// negative side of achado #2's wsDir fallback: a path outside BOTH
// analyzeBase and the registered workspace's directory must still be
// rejected, not silently accepted because a fallback base was configured.
func TestHandleRootsAdd_OutOfBaseRejectedEvenWithWsDirFallback(t *testing.T) {
	analyzeBase := t.TempDir()
	wsDir := t.TempDir()
	outside := t.TempDir()
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	h := &DomainMapHandlers{analyzeBase: analyzeBase, rootSvc: rootSvc, wsRepo: &fakeWsRepo{dir: wsDir}}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-add",
		jsonBody(t, map[string]string{"workspace_id": "ws", "name": "outside-go", "path": outside, "language": "go"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("out-of-base path (neither analyzeBase nor wsDir): got status %d, want 400 (body: %s)", w.Code, w.Body)
	}
}

// TestHandleRootsAdd_WsDirFallbackConfinesRegistration is the positive
// counterpart: a path outside analyzeBase but INSIDE the registered
// workspace's directory must be accepted via the wsDir fallback — the same
// convention resolveAnalyzeOptions already applies (CD-957).
func TestHandleRootsAdd_WsDirFallbackConfinesRegistration(t *testing.T) {
	analyzeBase := t.TempDir()
	wsDir := t.TempDir()
	backend := filepath.Join(wsDir, "backend")
	if err := os.Mkdir(backend, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	h := &DomainMapHandlers{analyzeBase: analyzeBase, rootSvc: rootSvc, wsRepo: &fakeWsRepo{dir: wsDir}}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-add",
		jsonBody(t, map[string]string{"workspace_id": "ws", "name": "backend-go", "path": backend, "language": "go"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("path inside wsDir fallback: got status %d, want 200 (body: %s)", w.Code, w.Body)
	}
}

// TestHandleRootsAdd_StoresCanonicalizedPath is the regression test for
// round-1 review Minor #2: every existing roots-add test only asserts the
// HTTP status (or, at most, Roots[0].Name) — none inspects the returned or
// persisted Path. Mutating `path = cleanPath` to `_ = cleanPath` (using the
// raw, uncanonicalized req.Path for registration instead of confineRoot's
// output) passes every existing test. This matters because PathsOverlap
// (the cross-scope-prune defence, domain_root_service.go) is Clean-only —
// it does not resolve `..` segments or symlinks itself, so a root
// registered with a raw path containing `..` could evade the overlap check
// while a canonicalized registration of the identical physical directory
// would not.
func TestHandleRootsAdd_StoresCanonicalizedPath(t *testing.T) {
	base := t.TempDir()
	backend := filepath.Join(base, "backend")
	if err := os.Mkdir(backend, 0o755); err != nil {
		t.Fatal(err)
	}
	// t.TempDir() on macOS returns a path under /var/folders/..., a symlink
	// to /private/var/folders/...; confineRoot's canonicalDir resolves
	// symlinks, so the expected path must too.
	evalBackend, err := filepath.EvalSymlinks(backend)
	if err != nil {
		t.Fatalf("EvalSymlinks(backend): %v", err)
	}
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	h := &DomainMapHandlers{analyzeBase: base, rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	// A path with a literal ".." segment that still resolves to the SAME
	// physical directory as `backend` — confineRoot must canonicalize this,
	// not register the raw, uncleaned string. Built via string
	// concatenation, NOT filepath.Join: Join calls Clean internally and
	// would silently collapse the ".." before the test ever sends it,
	// making the assertion vacuous.
	dirty := backend + string(filepath.Separator) + ".." + string(filepath.Separator) + "backend"
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-add",
		jsonBody(t, map[string]string{"workspace_id": "ws", "name": "backend-go", "path": dirty, "language": "go"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("roots-add: got %d, want 200 (body: %s)", w.Code, w.Body)
	}
	var addResp domainRootJSON
	decodeBody(t, w, &addResp)
	if addResp.Path != evalBackend {
		t.Errorf("roots-add response Path = %q, want canonicalized %q (raw \"..\"-containing path must not be stored verbatim)", addResp.Path, evalBackend)
	}

	listReq := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-list",
		jsonBody(t, map[string]string{"workspace_id": "ws"}))
	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, listReq)
	var listResp rootsListResp
	decodeBody(t, w2, &listResp)
	if len(listResp.Roots) != 1 || listResp.Roots[0].Path != evalBackend {
		t.Errorf("roots-list: got %+v, want 1 root with canonicalized Path %q", listResp.Roots, evalBackend)
	}
}

// TestHandleRootsAdd_InsideDefaultIgnoredDirRejected is the regression test
// for CD-DOMAINMAP-ROOTS-IGNORE-DEFAULT-BYPASS: a domain root registered at
// <workspace>/.ukar/worktrees/CT-XXX/... passed confinement (it's inside
// base, it exists on disk) and was silently accepted, even though ".ukar" is
// already in domainmap.DefaultIgnoreDirs — the same list the analysis/RAG
// walkers use to skip children. The walkers only ever see directory names
// they encounter *during* a walk starting from a configured root; they
// never see the ancestor segments of the root itself, so a root planted
// inside an ignored directory bypassed that protection entirely. Reported
// live from workspace BACK-END: ".ukar/worktree" ended up in its domain map
// and RAG index.
func TestHandleRootsAdd_InsideDefaultIgnoredDirRejected(t *testing.T) {
	base := t.TempDir()
	worktree := filepath.Join(base, ".ukar", "worktrees", "CT-001")
	if err := os.MkdirAll(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	h := &DomainMapHandlers{analyzeBase: base, rootSvc: rootSvc}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-add",
		jsonBody(t, map[string]string{"workspace_id": "ws", "name": "worktree-leak", "path": worktree, "language": "go"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("root inside .ukar: got status %d, want 400 (body: %s)", w.Code, w.Body)
	}
	if !strings.Contains(w.Body.String(), ".ukar") {
		t.Errorf("error body must name the ignored directory component that matched, got: %s", w.Body)
	}

	listReq := httptest.NewRequest(http.MethodPost, "/tools/domainmap.roots-list",
		jsonBody(t, map[string]string{"workspace_id": "ws"}))
	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, listReq)
	var listResp rootsListResp
	decodeBody(t, w2, &listResp)
	if len(listResp.Roots) != 0 {
		t.Errorf("rejected registration must not persist: got %+v", listResp.Roots)
	}
}
