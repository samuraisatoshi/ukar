package raghttp

// domainmap_ignore_test.go — CD-DOMAINMAP-ROOTS-HARDENING achado #3
// regression tests: handleGenerateIgnoreFile must confine its resolved root
// (falling back to the registered workspace's directory, same convention as
// resolveAnalyzeOptions/CD-957) before any filesystem read or write. Before
// this fix, a caller-supplied root= was used unconfined by
// techStackPatterns/gitignorePatterns (reads) and os.WriteFile (writes
// .domain-and-rag-ignore into it) — a path-traversal write primitive
// (OWASP A01/A05).

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestHandleGenerateIgnoreFile_OutOfBaseRejected(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()
	h := &DomainMapHandlers{analyzeBase: base}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.generate-ignore-file",
		jsonBody(t, map[string]string{"workspace_id": "ws", "root": outside}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("out-of-base root: got status %d, want 400 (body: %s)", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(outside, ".domain-and-rag-ignore")); err == nil {
		t.Error("rejected root must NOT have a .domain-and-rag-ignore written into it")
	}
}

func TestHandleGenerateIgnoreFile_ConfinedRootWrites(t *testing.T) {
	base := t.TempDir()
	h := &DomainMapHandlers{analyzeBase: base}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.generate-ignore-file",
		jsonBody(t, map[string]string{"workspace_id": "ws", "root": base}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("in-base root: got status %d, want 200 (body: %s)", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(base, ".domain-and-rag-ignore")); err != nil {
		t.Errorf(".domain-and-rag-ignore not written into confined root: %v", err)
	}
}

// TestHandleGenerateIgnoreFile_WsDirFallbackConfines proves the wsDir
// fallback: a root= outside analyzeBase but INSIDE the registered
// workspace's directory must still be accepted (same convention as
// resolveAnalyzeOptions/handleRootsAdd's wsDir fallback, CD-957).
func TestHandleGenerateIgnoreFile_WsDirFallbackConfines(t *testing.T) {
	analyzeBase := t.TempDir()
	wsDir := t.TempDir()
	h := &DomainMapHandlers{analyzeBase: analyzeBase, wsRepo: &fakeWsRepo{dir: wsDir}}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.generate-ignore-file",
		jsonBody(t, map[string]string{"workspace_id": "ws", "root": wsDir}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("root inside wsDir fallback: got status %d, want 200 (body: %s)", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(wsDir, ".domain-and-rag-ignore")); err != nil {
		t.Errorf(".domain-and-rag-ignore not written into wsDir-confined root: %v", err)
	}
}

// TestHandleGenerateIgnoreFile_WsDirDefaultOutOfAnalyzeBaseStillConfines
// exercises the no-root-provided default path (root defaults to the
// workspace's own Directory) when that directory sits outside analyzeBase —
// it must still resolve via the wsDir-fallback confinement, not be rejected
// just because it defaulted rather than being explicitly passed.
func TestHandleGenerateIgnoreFile_WsDirDefaultOutOfAnalyzeBaseStillConfines(t *testing.T) {
	analyzeBase := t.TempDir()
	wsDir := t.TempDir()
	h := &DomainMapHandlers{analyzeBase: analyzeBase, wsRepo: &fakeWsRepo{dir: wsDir}}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.generate-ignore-file",
		jsonBody(t, map[string]string{"workspace_id": "ws"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("default wsDir root: got status %d, want 200 (body: %s)", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(wsDir, ".domain-and-rag-ignore")); err != nil {
		t.Errorf(".domain-and-rag-ignore not written into default wsDir root: %v", err)
	}
}

// TestHandleGenerateIgnoreFile_OutOfBaseRejectedEvenWithWsDirFallback is the
// regression test for round-1 review Major #1(a): the 4 tests above never
// combined a non-nil wsRepo with a root outside BOTH analyzeBase and wsDir —
// exactly the gap roots-add's equivalent test (T02) already covered. Without
// this, a mutation of the guard (`if cerr != nil && wsDir == ""`, i.e.
// "reject only when there is no fallback base at all") passes every existing
// test while restoring the full path-traversal write primitive whenever
// wsRepo resolves a workspace — which is always true in production
// (register_data.go wires deps.wsRepo unconditionally).
func TestHandleGenerateIgnoreFile_OutOfBaseRejectedEvenWithWsDirFallback(t *testing.T) {
	analyzeBase := t.TempDir()
	wsDir := t.TempDir()
	outside := t.TempDir()
	h := &DomainMapHandlers{analyzeBase: analyzeBase, wsRepo: &fakeWsRepo{dir: wsDir}}

	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.generate-ignore-file",
		jsonBody(t, map[string]string{"workspace_id": "ws", "root": outside}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("out-of-base root (neither analyzeBase nor wsDir): got status %d, want 400 (body: %s)", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(outside, ".domain-and-rag-ignore")); err == nil {
		t.Error("rejected root must NOT have a .domain-and-rag-ignore written into it, even with a wsDir fallback configured")
	}
}

// TestHandleGenerateIgnoreFile_RelativeRootResolvesToCanonicalPath is the
// regression test for round-1 review Major #1(b): a live confinement
// escape, not just a missing-test gap. confineRoot("."), relative to
// analyzeBase, legitimately succeeds (filepath.Join(analyzeBase, ".") ==
// analyzeBase) — so the 400 branch never fires — but if the code used the
// RAW root="." instead of confineRoot's canonical absolute output for the
// downstream filepath.Join/os.WriteFile, the write would land relative to
// the DAEMON's current working directory instead of analyzeBase, wherever
// that happens to be at request time. A status-only assertion (as every
// other test in this file uses) can never catch this class of bug — the
// request still returns 200, it just writes to the wrong place. This test
// asserts the response's Path is the canonical absolute path under
// analyzeBase, and that nothing was written into the (deliberately
// different) process cwd.
func TestHandleGenerateIgnoreFile_RelativeRootResolvesToCanonicalPath(t *testing.T) {
	analyzeBase := t.TempDir()
	// t.TempDir() on macOS returns a path under /var/folders/..., a symlink
	// to /private/var/folders/...; confineRoot's canonicalDir resolves
	// symlinks, so the expected path must too, or this assertion would fail
	// on a platform-specific technicality unrelated to what's being tested.
	evalAnalyzeBase, err := filepath.EvalSymlinks(analyzeBase)
	if err != nil {
		t.Fatalf("EvalSymlinks(analyzeBase): %v", err)
	}
	otherCwd := t.TempDir()
	t.Chdir(otherCwd)

	h := &DomainMapHandlers{analyzeBase: analyzeBase}
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.generate-ignore-file",
		jsonBody(t, map[string]string{"workspace_id": "ws", "root": "."}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("relative root \".\": got status %d, want 200 (body: %s)", w.Code, w.Body)
	}
	var resp generateIgnoreFileResp
	decodeBody(t, w, &resp)

	wantPath := filepath.Join(evalAnalyzeBase, ".domain-and-rag-ignore")
	if resp.Path != wantPath {
		t.Errorf("response Path = %q, want canonical absolute path %q (relative root must resolve against analyzeBase, not the process cwd)", resp.Path, wantPath)
	}
	if _, err := os.Stat(wantPath); err != nil {
		t.Errorf(".domain-and-rag-ignore not written into analyzeBase: %v", err)
	}
	if _, err := os.Stat(filepath.Join(otherCwd, ".domain-and-rag-ignore")); err == nil {
		t.Error(".domain-and-rag-ignore must NOT be written into the process cwd — confinement escape")
	}
}
