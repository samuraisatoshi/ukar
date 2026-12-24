package raghttp

// domainmap_caller_parity_test.go — CD-DOMAINMAP-ANALYZE-CALLER-PARITY
// regression test: handleAnalyze, handleAnalyzeAsync and handleEntityEnrich
// all route through the shared resolveAnalyzeOptions and MUST resolve the
// SAME logical request to the SAME ExtractOptions (hence the same
// ComputeScopeKey). This is the test that would catch a caller silently
// drifting away from resolveAnalyzeOptions again.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// fakeJobsPort is a minimal analyzeJobPort stub that captures the opts
// resolveAnalyzeOptions produced, without running a real background job.
type fakeJobsPort struct {
	lastOpts domainmap.ExtractOptions
}

func (f *fakeJobsPort) Start(_ context.Context, workspaceID string, opts domainmap.ExtractOptions) (dmapp.AnalyzeJobView, bool, error) {
	f.lastOpts = opts
	return dmapp.AnalyzeJobView{WorkspaceID: workspaceID, Status: dmapp.AnalyzeJobRunning}, true, nil
}

func (f *fakeJobsPort) Status(_, _ string) (dmapp.AnalyzeJobView, bool) {
	return dmapp.AnalyzeJobView{}, false
}

// callerParityHandlers wires all 3 production Analyze entry points against
// the SAME wsRepo/rootSvc/analyzeBase, so a single logical request can be
// replayed against each and their resolved ExtractOptions compared.
type callerParityHandlers struct {
	tierA *DomainMapHandlers
	async *DomainMapAnalyzeJobHandlers
	tierB *DomainMapTierBHandlers
	azA   *fakeAnalyzer
	azB   *fakeAnalyzer
	jobs  *fakeJobsPort
}

// newCallerParityHandlers wires all 3 handlers with IDENTICAL wsRepo/rootSvc/
// analyzeBase — wsRepo is threaded through (not always nil) so the
// confineRoot(wsDir, root) fallback branch (CD-957) gets real coverage, not
// just the analyzeBase branch.
func newCallerParityHandlers(analyzeBase string, rootSvc *dmapp.DomainRootService, wsRepo wsdomain.WorkspaceRepository) *callerParityHandlers {
	azA := &fakeAnalyzer{snap: domainmap.Snapshot{ID: "tier-a"}}
	azB := &fakeAnalyzer{snap: domainmap.Snapshot{ID: "tier-b"}}
	jobs := &fakeJobsPort{}
	return &callerParityHandlers{
		tierA: &DomainMapHandlers{analyzer: azA, analyzeBase: analyzeBase, rootSvc: rootSvc, wsRepo: wsRepo},
		async: NewDomainMapAnalyzeJobHandlers(jobs, wsRepo, analyzeBase, rootSvc),
		tierB: &DomainMapTierBHandlers{analyzer: azB, analyzeBase: analyzeBase, rootSvc: rootSvc, wsRepo: wsRepo},
		azA:   azA,
		azB:   azB,
		jobs:  jobs,
	}
}

// resolvedOpts replays body against all 3 callers and returns their resolved
// ExtractOptions in the order [handleAnalyze, handleAnalyzeAsync, handleEntityEnrich].
func (c *callerParityHandlers) resolvedOpts(t *testing.T, body map[string]string) [3]domainmap.ExtractOptions {
	t.Helper()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze", jsonBody(t, body))
	c.tierA.handleAnalyze(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleAnalyze: status %d (body: %s)", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze-async", jsonBody(t, body))
	c.async.handleAnalyzeAsync(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("handleAnalyzeAsync: status %d (body: %s)", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/tools/domainmap.entity-enrich", jsonBody(t, body))
	c.tierB.handleEntityEnrich(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleEntityEnrich: status %d (body: %s)", rec.Code, rec.Body)
	}

	return [3]domainmap.ExtractOptions{c.azA.lastOpts, c.jobs.lastOpts, c.azB.lastOpts}
}

// expectStatus replays body against all 3 callers and asserts each returns
// wantStatus — used for shared-failure-mode assertions (e.g. the ambiguous
// domain-root Language match, which must fail identically on all 3, not
// silently succeed on any of them).
func (c *callerParityHandlers) expectStatus(t *testing.T, body map[string]string, wantStatus int) {
	t.Helper()
	names := [3]string{"handleAnalyze", "handleAnalyzeAsync", "handleEntityEnrich"}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze", jsonBody(t, body))
	c.tierA.handleAnalyze(rec, req)
	if rec.Code != wantStatus {
		t.Errorf("%s: status %d, want %d (body: %s)", names[0], rec.Code, wantStatus, rec.Body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/tools/domainmap.analyze-async", jsonBody(t, body))
	c.async.handleAnalyzeAsync(rec, req)
	if rec.Code != wantStatus {
		t.Errorf("%s: status %d, want %d (body: %s)", names[1], rec.Code, wantStatus, rec.Body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/tools/domainmap.entity-enrich", jsonBody(t, body))
	c.tierB.handleEntityEnrich(rec, req)
	if rec.Code != wantStatus {
		t.Errorf("%s: status %d, want %d (body: %s)", names[2], rec.Code, wantStatus, rec.Body)
	}
}

// assertParity fails the test unless all 3 resolved options share the same
// Root, Language and Mode — and therefore the same ComputeScopeKey.
func assertParity(t *testing.T, label string, opts [3]domainmap.ExtractOptions) {
	t.Helper()
	names := [3]string{"handleAnalyze", "handleAnalyzeAsync", "handleEntityEnrich"}
	want := domainmap.ComputeScopeKey(opts[0].Root, opts[0].Language, opts[0].Mode)
	for i := 1; i < 3; i++ {
		if opts[i].Root != opts[0].Root {
			t.Errorf("%s: %s Root = %q, want %q (same as handleAnalyze)", label, names[i], opts[i].Root, opts[0].Root)
		}
		if opts[i].Language != opts[0].Language {
			t.Errorf("%s: %s Language = %q, want %q", label, names[i], opts[i].Language, opts[0].Language)
		}
		if opts[i].Mode != opts[0].Mode {
			t.Errorf("%s: %s Mode = %q, want %q", label, names[i], opts[i].Mode, opts[0].Mode)
		}
		if opts[i].WorkspaceID != opts[0].WorkspaceID {
			t.Errorf("%s: %s WorkspaceID = %q, want %q", label, names[i], opts[i].WorkspaceID, opts[0].WorkspaceID)
		}
		// IgnorePatterns is derived from cleanRoot (readDomainAndRagIgnore) —
		// a caller that reintroduced inline ExtractOptions construction
		// without this call would still pass every Root/Language/Mode/
		// ComputeScopeKey assertion above (round-4 review Minor #5).
		if !slices.Equal(opts[i].IgnorePatterns, opts[0].IgnorePatterns) {
			t.Errorf("%s: %s IgnorePatterns = %v, want %v", label, names[i], opts[i].IgnorePatterns, opts[0].IgnorePatterns)
		}
		got := domainmap.ComputeScopeKey(opts[i].Root, opts[i].Language, opts[i].Mode)
		if got != want {
			t.Errorf("%s: %s ComputeScopeKey = %q, want %q", label, names[i], got, want)
		}
	}
}

// (a) root relativo — the SAME relative root string resolves (via confineRoot's
// filepath.Abs against cwd) to the SAME absolute, in-base directory for all 3.
func TestCallerParity_RelativeRoot(t *testing.T) {
	base := t.TempDir()
	sub := filepath.Join(base, "backend")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(base)

	h := newCallerParityHandlers(base, nil, nil)
	opts := h.resolvedOpts(t, map[string]string{"workspace_id": "ws", "root": "backend", "mode": "syntax"})
	assertParity(t, "relative root", opts)
}

// (b) root que atravessa symlink, SEM language explícita — exercises
// resolveLanguageByCanonicalPath's actual purpose (achado #2): the registry
// entry is registered at the REAL (pre-symlink) path, the request goes
// through the symlink, and all 3 callers must still inherit the SAME
// registered Language via canonicalDir on both sides of the comparison.
func TestCallerParity_SymlinkRootInheritsRegisteredLanguage(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "real-go", real, "go"); err != nil {
		t.Fatal(err)
	}

	h := newCallerParityHandlers(base, rootSvc, nil)
	opts := h.resolvedOpts(t, map[string]string{"workspace_id": "ws", "root": link, "mode": "syntax"})
	assertParity(t, "symlink root", opts)
	if opts[0].Language != "go" {
		t.Fatalf("expected Language inherited through symlink resolution, got %q", opts[0].Language)
	}
}

// (c) root batendo um DomainRoot registrado com Language não-vazia — all 3
// must inherit the SAME registered Language for the identical raw root.
func TestCallerParity_RegisteredRootInheritsLanguage(t *testing.T) {
	base := t.TempDir()
	backend := filepath.Join(base, "backend")
	if err := os.Mkdir(backend, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "backend-go", backend, "go"); err != nil {
		t.Fatal(err)
	}

	h := newCallerParityHandlers(base, rootSvc, nil)
	opts := h.resolvedOpts(t, map[string]string{"workspace_id": "ws", "root": backend, "mode": "syntax"})
	assertParity(t, "registered root", opts)
	if opts[0].Language != "go" {
		t.Fatalf("expected Language inherited from registry, got %q", opts[0].Language)
	}
}

// (d) variação de string do MESMO path registrado (trailing slash) — achado
// #8's regression case: a cosmetically different but physically identical
// spelling of a registered path must still inherit Language identically.
func TestCallerParity_StringVariantOfRegisteredRoot(t *testing.T) {
	base := t.TempDir()
	backend := filepath.Join(base, "backend")
	if err := os.Mkdir(backend, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "backend-go", backend, "go"); err != nil {
		t.Fatal(err)
	}

	h := newCallerParityHandlers(base, rootSvc, nil)
	opts := h.resolvedOpts(t, map[string]string{"workspace_id": "ws", "root": backend + string(filepath.Separator), "mode": "syntax"})
	assertParity(t, "string-variant root", opts)
	if opts[0].Language != "go" {
		t.Fatalf("expected Language inherited despite trailing-slash spelling, got %q", opts[0].Language)
	}
}

// TestCallerParity_DifferentSpellingsResolveToSameScopeKey is the test the
// code review flagged as missing: the 4 scenarios above only ever compare
// callers WITHIN a single request. This compares TWO SEPARATE requests for
// the SAME physical root spelled differently — RAW registered path vs a
// SYMLINK to it — against EACH OTHER. A trailing-slash pairing is
// tautological here: filepath.Clean already strips the trailing separator,
// so even the OLD (pre-fix) path-based lookup matched both spellings
// identically (round-2 review Major #4). Only a symlink pairing actually
// discriminates: pre-fix, the symlink spelling resolved Language="" while
// the raw spelling resolved "go" — this test would have failed against that
// code and passes only because confineRoot now runs before the Language
// lookup and both sides of the comparison go through canonicalDir.
func TestCallerParity_DifferentSpellingsResolveToSameScopeKey(t *testing.T) {
	base := t.TempDir()
	backend := filepath.Join(base, "backend")
	if err := os.Mkdir(backend, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "backend-link")
	if err := os.Symlink(backend, link); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "backend-go", backend, "go"); err != nil {
		t.Fatal(err)
	}

	h := newCallerParityHandlers(base, rootSvc, nil)
	raw := h.resolvedOpts(t, map[string]string{"workspace_id": "ws", "root": backend, "mode": "syntax"})
	symlinked := h.resolvedOpts(t, map[string]string{"workspace_id": "ws", "root": link, "mode": "syntax"})

	rawKey := domainmap.ComputeScopeKey(raw[0].Root, raw[0].Language, raw[0].Mode)
	symlinkedKey := domainmap.ComputeScopeKey(symlinked[0].Root, symlinked[0].Language, symlinked[0].Mode)
	if rawKey != symlinkedKey {
		t.Fatalf("same physical root spelled differently must compute the SAME ComputeScopeKey: raw=%q (root=%q lang=%q) vs symlink=%q (root=%q lang=%q)",
			rawKey, raw[0].Root, raw[0].Language, symlinkedKey, symlinked[0].Root, symlinked[0].Language)
	}
}

// TestCallerParity_RootNameAuthoritativeOverDuplicatePath is the direct
// regression test for achado #1: dm_domain_roots is keyed by
// (workspace_id, name), so the SAME physical path can legitimately be
// registered under two different names with two different languages (the
// same pattern analyze-all keys by {Path, Language, Mode}). root_name's OWN
// registered Language must always be used — re-deriving Language from the
// resolved Root by path would nondeterministically pick whichever OTHER
// name happens to be returned first for that shared path.
func TestCallerParity_RootNameAuthoritativeOverDuplicatePath(t *testing.T) {
	base := t.TempDir()
	shared := filepath.Join(base, "shared")
	if err := os.Mkdir(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "api-go", shared, "go"); err != nil {
		t.Fatal(err)
	}
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "api-ts", shared, "typescript"); err != nil {
		t.Fatal(err)
	}

	h := newCallerParityHandlers(base, rootSvc, nil)
	opts := h.resolvedOpts(t, map[string]string{"workspace_id": "ws", "root_name": "api-ts", "mode": "syntax"})
	assertParity(t, "root_name with duplicate path", opts)
	if opts[0].Language != "typescript" {
		t.Fatalf("root_name=%q must use its OWN registered language, got %q", "api-ts", opts[0].Language)
	}
}

// TestCallerParity_WsDirFallbackConfinement exercises the confineRoot(wsDir,
// root) fallback branch (CD-957): analyzeBase deliberately does NOT contain
// the requested root, so confineRoot(analyzeBase, root) must fail and all 3
// callers must fall back to confineRoot(wsRepo's workspace Directory, root)
// to succeed — previously untested for handleEntityEnrich/handleAnalyzeAsync.
func TestCallerParity_WsDirFallbackConfinement(t *testing.T) {
	analyzeBase := t.TempDir()
	wsBase := t.TempDir()
	wsRoot := filepath.Join(wsBase, "svc")
	if err := os.Mkdir(wsRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	h := newCallerParityHandlers(analyzeBase, nil, &fakeWsRepo{dir: wsBase})
	opts := h.resolvedOpts(t, map[string]string{"workspace_id": "ws", "root": wsRoot, "mode": "syntax"})
	assertParity(t, "wsDir fallback confinement", opts)
}

// TestCallerParity_WsRepoAndRootSvcCombined exercises wsRepo AND rootSvc
// together (round-2 review Minor #9): analyzeBase does NOT contain the
// root, only the workspace's own Directory does (wsDir fallback), AND that
// SAME directory is also registered in rootSvc with a non-empty Language —
// so both the confineRoot(wsDir, root) branch and the registry-Language
// inheritance branch fire on the SAME request, for all 3 callers.
func TestCallerParity_WsRepoAndRootSvcCombined(t *testing.T) {
	analyzeBase := t.TempDir()
	wsBase := t.TempDir()
	wsRoot := filepath.Join(wsBase, "svc")
	if err := os.Mkdir(wsRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "svc-go", wsRoot, "go"); err != nil {
		t.Fatal(err)
	}

	h := newCallerParityHandlers(analyzeBase, rootSvc, &fakeWsRepo{dir: wsBase})
	opts := h.resolvedOpts(t, map[string]string{"workspace_id": "ws", "root": wsRoot, "mode": "syntax"})
	assertParity(t, "wsRepo+rootSvc combined", opts)
	if opts[0].Language != "go" {
		t.Fatalf("expected Language inherited via registry while root resolved via wsDir fallback, got %q", opts[0].Language)
	}
}

// TestCallerParity_DefaultWsDirNoRootProvided exercises the pure default
// path (no root, no root_name — just workspace_id), the most common MCP
// call shape, previously untested for cross-caller parity.
func TestCallerParity_DefaultWsDirNoRootProvided(t *testing.T) {
	wsBase := t.TempDir()

	h := newCallerParityHandlers(t.TempDir(), nil, &fakeWsRepo{dir: wsBase})
	opts := h.resolvedOpts(t, map[string]string{"workspace_id": "ws", "mode": "syntax"})
	assertParity(t, "default wsDir, no root/root_name", opts)
	if opts[0].Root == "" {
		t.Fatal("expected Root resolved from wsDir default, got empty")
	}
}

// TestCallerParity_AmbiguousDuplicatePathViaRawRootStaysEmpty is the direct
// regression test for round-2 review Major #3 (achado #1's residual): a raw
// root= (not root_name) that canonicalizes to a path registered under TWO
// names with DIFFERENT languages must NOT guess — Language stays ""
// (documented "extract all languages" default), deterministically, and all
// 3 callers must agree on that "" consistently. Round-3 review briefly
// turned this into a 409 (Major #4); round-4 review reverted that (Major
// #2 there) because Language="" is a valid, deliberate outcome here, not a
// silent guess — failing loud would have blocked the polyglot-monorepo use
// case EP-DOMAINMAP-MULTI-ROOT exists to support.
func TestCallerParity_AmbiguousDuplicatePathViaRawRootStaysEmpty(t *testing.T) {
	base := t.TempDir()
	shared := filepath.Join(base, "shared")
	if err := os.Mkdir(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := newFakeDomainRootRepo()
	rootSvc := dmapp.NewDomainRootService(repo)
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "api-go", shared, "go"); err != nil {
		t.Fatal(err)
	}
	if _, err := rootSvc.AddRoot(context.Background(), "ws", "api-ts", shared, "typescript"); err != nil {
		t.Fatal(err)
	}

	h := newCallerParityHandlers(base, rootSvc, nil)
	opts := h.resolvedOpts(t, map[string]string{"workspace_id": "ws", "root": shared, "mode": "syntax"})
	assertParity(t, "ambiguous duplicate path via raw root", opts)
	if opts[0].Language != "" {
		t.Fatalf("ambiguous duplicate-path match must fall back to Language=\"\" (all languages), got %q", opts[0].Language)
	}
}

// TestTierB_EntityEnrich_ConfineRootRejectsOutOfBase is the regression test
// for achado #4: handleEntityEnrich used to skip confineRoot entirely (a
// path-confinement bypass, OWASP A01/A05). It must now reject an
// out-of-base root exactly like handleAnalyze does (see
// TestHandleAnalyze_OutOfBaseRejectedNoPathLeak in rootguard_test.go).
func TestTierB_EntityEnrich_ConfineRootRejectsOutOfBase(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()
	fake := &recordingAnalyzer{}
	h := &DomainMapTierBHandlers{analyzer: fake, analyzeBase: base}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.entity-enrich", strings.NewReader(analyzeBody(outside)))
	h.handleEntityEnrich(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("out-of-base root: want 400, got %d (body: %s)", rec.Code, rec.Body)
	}
	if fake.called {
		t.Error("analyzer MUST NOT be invoked for an out-of-base root")
	}
}

// TestCallerParity_InvalidModeRejectedByAllThree is the regression test for
// achado #7: handleAnalyze already validated mode via IsValidExtractMode,
// but handleAnalyzeAsync and handleEntityEnrich didn't — an invalid mode
// would persist a phantom scope_key that's never cleaned up. All 3 must
// now reject an invalid mode identically (round-4 review Minor #5).
func TestCallerParity_InvalidModeRejectedByAllThree(t *testing.T) {
	base := t.TempDir()
	h := newCallerParityHandlers(base, nil, nil)
	h.expectStatus(t, map[string]string{"workspace_id": "ws", "root": base, "mode": "bogus"}, http.StatusBadRequest)
}

// TestCallerParity_RootNameWithNilRootSvcReturns500 is the regression test
// for CD-DOMAINMAP-ROOTS-HARDENING achado #1: a root_name request against a
// nil rootSvc is a server-side wiring fault (the registry was never
// injected), not a client input error — it must be 500, matching
// handleRootsAdd/-list/-remove's identical rootSvc==nil check
// (domainmap_roots.go). Before this fix, resolveAnalyzeOptions returned 400
// here, the one caller-shared path left inconsistent with the roots-* CRUD
// handlers.
func TestCallerParity_RootNameWithNilRootSvcReturns500(t *testing.T) {
	base := t.TempDir()
	h := newCallerParityHandlers(base, nil, nil)
	h.expectStatus(t, map[string]string{"workspace_id": "ws", "root_name": "backend-go", "mode": "syntax"}, http.StatusInternalServerError)
}
