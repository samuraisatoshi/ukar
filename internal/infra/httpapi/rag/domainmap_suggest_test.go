package raghttp

// domainmap_suggest_test.go — CD-WEB-DOMAINMAP-WIZARD: endpoint coverage for
// domainmap.suggest-roots. Verifies deterministic detection over a real
// on-disk UKAR-shaped tree, path confinement, and that advisory reports
// unavailable (not an error) when no local inference is wired.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func writeFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func writeUKARTree(t *testing.T, dir string) {
	t.Helper()
	writeFile(t, dir, "go.mod", "module ukar-core\n")
	writeFile(t, dir, "internal/app/service.go", "package app\n")
	writeFile(t, dir, "cmd/ukar-core/main.go", "package main\n")
	writeFile(t, dir, "ukar-web/package.json", "{}")
	writeFile(t, dir, "ukar-web/tsconfig.json", "{}")
	writeFile(t, dir, "ukar-web/src/index.ts", "export {}\n")
	writeFile(t, dir, "ukar-mcp/package.json", "{}")
	writeFile(t, dir, "ukar-mcp/tsconfig.json", "{}")
	writeFile(t, dir, "ukar-mcp/src/server.ts", "export {}\n")
	writeFile(t, dir, "viewer/package.json", "{}")
	writeFile(t, dir, "viewer/tsconfig.json", "{}")
	writeFile(t, dir, "viewer/pages/index.tsx", "export default 1\n")
	writeFile(t, dir, "node_modules/dep/package.json", "{}")
}

func TestHandleSuggestRoots_UKARTree(t *testing.T) {
	wsDir := t.TempDir()
	writeUKARTree(t, wsDir)

	h := &DomainMapHandlers{analyzeBase: wsDir, wsRepo: &fakeWsRepo{dir: wsDir}}
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.suggest-roots",
		jsonBody(t, map[string]string{"workspace_id": "ws"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status %d, want 200 (body: %s)", w.Code, w.Body)
	}
	var resp suggestRootsResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v (body: %s)", err, w.Body)
	}

	var paths []string
	for _, s := range resp.Suggestions {
		paths = append(paths, s.Path)
	}
	sort.Strings(paths)
	want := []string{"cmd", "internal", "ukar-mcp", "ukar-web", "viewer"}
	if len(paths) != len(want) {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Fatalf("paths = %v, want %v", paths, want)
		}
	}
	// Advisory is unavailable (no inference wired) — an absent capability, not
	// a server error. The deterministic suggestions are still returned.
	if resp.Advisory.Available {
		t.Error("advisory should be unavailable when inference is nil")
	}
	if resp.Advisory.Reason == "" {
		t.Error("advisory-unavailable must carry a reason")
	}
}

func TestHandleSuggestRoots_NoWorkspaceDir(t *testing.T) {
	// fakeWsRepo with empty dir ⇒ workspace has no directory ⇒ 400, not a crash.
	h := &DomainMapHandlers{analyzeBase: t.TempDir(), wsRepo: &fakeWsRepo{dir: ""}}
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.suggest-roots",
		jsonBody(t, map[string]string{"workspace_id": "ws"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("no-dir workspace: status %d, want 400 (body: %s)", w.Code, w.Body)
	}
}

func TestHandleSuggestRoots_MissingWorkspaceID(t *testing.T) {
	h := &DomainMapHandlers{analyzeBase: t.TempDir(), wsRepo: &fakeWsRepo{dir: t.TempDir()}}
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.suggest-roots",
		jsonBody(t, map[string]string{}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing workspace_id: status %d, want 400", w.Code)
	}
}
