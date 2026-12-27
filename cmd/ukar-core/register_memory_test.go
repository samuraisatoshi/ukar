package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	dsmi "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	inframi "github.com/samuraisatoshi/ukar/internal/infra/memoryindex"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

type fixedRoots []string

func (f fixedRoots) RootsForWorkspace(context.Context, string) ([]string, error) { return f, nil }

type memoryWorld struct {
	home, root, memDir, archive string
}

func topicFile(name, kind, desc, body string) string {
	return fmt.Sprintf("---\nname: %s\ndescription: %s\nmetadata:\n  type: %s\n---\n\n%s\n", name, desc, kind, body)
}

// newMemoryWorld makes a home with the folder that Claude Code uses for the root, 6 topic files and an old index.
func newMemoryWorld(t *testing.T) memoryWorld {
	t.Helper()
	w := memoryWorld{home: t.TempDir(), root: filepath.Join(t.TempDir(), "ws_root")}
	slugDir := filepath.Join(w.home, ".claude", "projects", dsmi.ProjectSlug(w.root))
	w.memDir, w.archive = filepath.Join(slugDir, "memory"), filepath.Join(slugDir, "memory-archive")
	if err := os.MkdirAll(w.memDir, 0o755); err != nil {
		t.Fatal(err)
	}
	topics := map[string]string{
		"feedback-trains.md": topicFile("feedback-trains", "feedback", "Trains run on rails and carry freight", "Trains run on rails."),
		"feedback-boats.md":  topicFile("feedback-boats", "feedback", "Boats float on water and carry people", "Boats float on water."),
		"feedback-planes.md": topicFile("feedback-planes", "feedback", "Planes fly in the air and carry cargo", "Planes fly in the air."),
		"reference-roads.md": topicFile("reference-roads", "reference", "Roads connect cities and towns", "Roads connect cities."),
		"project-bridges.md": topicFile("project-bridges", "project", "Bridges cross rivers and valleys", "Bridges cross rivers."),
		"user-profile.md":    topicFile("user-profile", "user", "The user likes dense answers", "The user likes dense answers."),
		"MEMORY.md":          "old index\n",
	}
	for n, text := range topics {
		if err := os.WriteFile(filepath.Join(w.memDir, n), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func (w memoryWorld) index(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(w.memDir, "MEMORY.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (w memoryWorld) backups(t *testing.T) []string {
	t.Helper()
	matches, _ := filepath.Glob(filepath.Join(w.archive, "*", "MEMORY-*.md"))
	return matches
}

// ollamaFor serves /api/embed with the vector function and counts the requests.
func ollamaFor(t *testing.T, vec func(string) []float64, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		var in struct {
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		vecs := make([][]float64, len(in.Input))
		for i, s := range in.Input {
			vecs[i] = vec(s)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": vecs})
	}))
}

func letters(s string) []float64 {
	v := make([]float64, 26)
	for _, c := range strings.ToLower(s) {
		if c >= 'a' && c <= 'z' {
			v[c-'a']++
		}
	}
	return v
}

// weak lets the lines of three memories win for every opening: a rate of 3 of 6.
func weak(s string) []float64 {
	line := strings.HasPrefix(s, "- ")
	switch {
	case line && (strings.Contains(s, "trains.md") || strings.Contains(s, "boats.md") || strings.Contains(s, "planes.md")):
		return []float64{1, 0}
	case line:
		return []float64{0, 1}
	}
	return []float64{1, 0}
}

func (w memoryWorld) mux(t *testing.T, ollamaURL string) *http.ServeMux {
	t.Helper()
	h, err := buildMemory(memoryOptions{Roots: fixedRoots{w.root}, Home: w.home, OllamaURL: ollamaURL, Model: "m1"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	h.Register(mux)
	return mux
}

func call(mux *http.ServeMux, path, body string, withWorkspace bool) (int, map[string]any, string) {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if withWorkspace {
		req.Header.Set("X-Ukar-Workspace", "WS")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var m map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	return rec.Code, m, rec.Body.String()
}

const (
	auditRoute   = "/tools/memory.audit"
	rebuildRoute = "/tools/memory.index-rebuild"
)

func TestMemoryWiringAuditAndRebuildThroughTheRoutes(t *testing.T) {
	w := newMemoryWorld(t)
	var hits atomic.Int32
	srv := ollamaFor(t, letters, &hits)
	defer srv.Close()
	mux := w.mux(t, srv.URL)

	code, m, body := call(mux, auditRoute, `{}`, true)
	cov := m["coverage"].(map[string]any)
	if code != 200 || m["current"].(map[string]any)["exists"] != true || cov["missing_total"] != 6.0 || hits.Load() != 0 {
		t.Fatalf("audit: status %d, embed requests %d, body %s", code, hits.Load(), body)
	}
	for _, text := range []string{"Trains run on rails", "carry freight", "likes dense answers", "old index"} {
		if strings.Contains(body, text) {
			t.Errorf("the audit holds memory text %q: %s", text, body)
		}
	}

	code, m, body = call(mux, auditRoute, `{"verify":true}`, true)
	ret, _ := m["retrieval"].(map[string]any)
	if code != 200 || ret == nil || ret["proposed_top3"].(float64) <= 0 || ret["current_top3"] != 0.0 || ret["current_missing"] != 6.0 || hits.Load() == 0 {
		t.Fatalf("audit with verify: status %d, body %s", code, body)
	}

	code, m, body = call(mux, rebuildRoute, `{"min_top3":0.1}`, true)
	if code != 200 || m["mode"] != "dry_run" || m["gates_pass"] != true || w.index(t) != "old index\n" || len(w.backups(t)) != 0 {
		t.Fatalf("dry run: status %d, body %s", code, body)
	}

	code, m, body = call(mux, rebuildRoute, `{"confirm":true,"min_top3":0.1}`, true)
	receipt, _ := m["receipt"].(map[string]any)
	backups := w.backups(t)
	if code != 200 || m["mode"] != "applied" || receipt == nil || len(backups) != 1 || !strings.HasPrefix(w.index(t), "# Memory index") {
		t.Fatalf("confirm: status %d, body %s, backups %v", code, body, backups)
	}
	old, _ := os.ReadFile(backups[0])
	sum := sha256.Sum256([]byte("old index\n"))
	// The receipt gives the real path: the temporary folder of macOS is a link, and the sink resolves it.
	wantPath, _ := filepath.EvalSymlinks(backups[0])
	if string(old) != "old index\n" || receipt["backup_sha256"] != hex.EncodeToString(sum[:]) || receipt["backup_path"] != wantPath {
		t.Fatalf("the backup does not match the receipt: %q, %v", old, receipt)
	}

	code, m, _ = call(mux, rebuildRoute, `{"confirm":true,"min_top3":0.1}`, true)
	if code != 200 || m["mode"] != "unchanged" || len(w.backups(t)) != 1 {
		t.Fatalf("second confirm: status %d, mode %v, backups %d", code, m["mode"], len(w.backups(t)))
	}
}

func TestMemoryWiringRefusalOfTheRetrievalGateIsA409AndWritesNothing(t *testing.T) {
	w := newMemoryWorld(t)
	var hits atomic.Int32
	srv := ollamaFor(t, weak, &hits)
	defer srv.Close()
	code, m, body := call(w.mux(t, srv.URL), rebuildRoute, `{"confirm":true}`, true)
	gates, _ := m["gates"].([]any)
	if code != http.StatusConflict || m["mode"] != "refused" || len(gates) != 1 || !strings.Contains(fmt.Sprint(gates[0]), "50%") || !strings.Contains(fmt.Sprint(gates[0]), "minimum is 90%") {
		t.Fatalf("status %d, body %s", code, body)
	}
	if w.index(t) != "old index\n" || len(w.backups(t)) != 0 {
		t.Fatal("a refused rebuild changed the folder")
	}
}

func TestMemoryWiringRefusesANonLocalOllamaBeforeAnyTextIsSent(t *testing.T) {
	w := newMemoryWorld(t)
	code, _, body := call(w.mux(t, "https://example.com"), auditRoute, `{"verify":true}`, true)
	if code != http.StatusForbidden || !strings.Contains(body, "no text is sent") {
		t.Fatalf("status %d, body %s", code, body)
	}
	if code, _, body := call(w.mux(t, "https://example.com"), rebuildRoute, `{"confirm":true}`, true); code != http.StatusForbidden || w.index(t) != "old index\n" {
		t.Fatalf("rebuild: status %d, body %s", code, body)
	}
}

func TestMemoryWiringAnOllamaThatIsDownIsA502WithASafeText(t *testing.T) {
	w := newMemoryWorld(t)
	srv := ollamaFor(t, letters, new(atomic.Int32))
	url := srv.URL
	srv.Close()
	code, _, body := call(w.mux(t, url), rebuildRoute, `{"confirm":true}`, true)
	if code != http.StatusBadGateway || !strings.Contains(body, "Ollama") || strings.Contains(body, url) || w.index(t) != "old index\n" {
		t.Fatalf("status %d, body %s", code, body)
	}
}

func TestMemoryWiringFolderErrors(t *testing.T) {
	w := newMemoryWorld(t)
	srv := ollamaFor(t, letters, new(atomic.Int32))
	defer srv.Close()

	other, err := buildMemory(memoryOptions{Roots: fixedRoots{filepath.Join(t.TempDir(), "no_folder_root")}, Home: w.home, OllamaURL: srv.URL, Model: "m1"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	other.Register(mux)
	if code, _, body := call(mux, auditRoute, `{}`, true); code != http.StatusNotFound || !strings.Contains(body, "no_folder_root") {
		t.Fatalf("a workspace with no memory folder: status %d, body %s", code, body)
	}

	linked := newMemoryWorld(t)
	outside := t.TempDir()
	if err := os.RemoveAll(linked.memDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, linked.memDir); err != nil {
		t.Fatal(err)
	}
	if code, _, body := call(linked.mux(t, srv.URL), rebuildRoute, `{"confirm":true}`, true); code != http.StatusForbidden || !strings.Contains(body, "outside") {
		t.Fatalf("a memory folder that is a link: status %d, body %s", code, body)
	}
	if left, _ := os.ReadDir(outside); len(left) != 0 {
		t.Fatalf("something was written outside the projects folder: %v", left)
	}
}

func TestMemoryWiringRefusesAPathAndABadShare(t *testing.T) {
	w := newMemoryWorld(t)
	srv := ollamaFor(t, letters, new(atomic.Int32))
	defer srv.Close()
	mux := w.mux(t, srv.URL)
	for name, tc := range map[string]struct{ route, body string }{
		"a path in the audit":   {auditRoute, `{"path":"/etc"}`},
		"a path in the rebuild": {rebuildRoute, `{"confirm":true,"memory_dir":"/etc"}`},
		"min_top3 above 1":      {rebuildRoute, `{"min_top3":1.5}`},
		"max_drop below 0":      {rebuildRoute, `{"max_drop":-0.5}`},
	} {
		if code, _, body := call(mux, tc.route, tc.body, true); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, body %s", name, code, body)
		}
	}
	if code, _, _ := call(mux, auditRoute, `{}`, false); code != http.StatusBadRequest {
		t.Errorf("no workspace header: status %d", code)
	}
	if w.index(t) != "old index\n" {
		t.Fatal("a bad request changed the folder")
	}
}

func TestMemoryRouteBudgetIsTiedToTheEmbeddingTimeout(t *testing.T) {
	for _, p := range []string{auditRoute, rebuildRoute} {
		budget, ok := httpapi.ModelBackedRouteBudgets()[p]
		if !ok {
			t.Fatalf("%s is not in ModelBackedRouteBudgets: the server write limit of 60 s would cut a call", p)
		}
		// One slow embedding request may use its whole timeout, and the passes that follow still need time.
		if floor := 2 * inframi.DefaultEmbedTimeout; budget < floor {
			t.Errorf("%s: budget %s is below 2 embedding timeouts of %s (%s)", p, budget, inframi.DefaultEmbedTimeout, floor)
		}
		if ceiling := 4 * time.Minute; budget > ceiling {
			t.Errorf("%s: budget %s is above %s: the proxy could give up before the timeout answer", p, budget, ceiling)
		}
	}
}

func TestBuildMemoryNeedsItsPorts(t *testing.T) {
	good := memoryOptions{Roots: fixedRoots{"/r"}, Home: "/h", OllamaURL: "http://localhost:11434", Model: "m"}
	for name, mut := range map[string]func(*memoryOptions){
		"no roots": func(o *memoryOptions) { o.Roots = nil }, "no home": func(o *memoryOptions) { o.Home = "" },
		"no url": func(o *memoryOptions) { o.OllamaURL = "" }, "no model": func(o *memoryOptions) { o.Model = "" },
	} {
		o := good
		mut(&o)
		if _, err := buildMemory(o); err == nil || !strings.Contains(err.Error(), "memory wiring") {
			t.Errorf("%s: error = %v, want a wiring error", name, err)
		}
	}
	if _, err := buildMemory(good); err != nil {
		t.Fatalf("good options: %v", err)
	}
}

func TestMemoryOptionsFromDepsUseTheOllamaAndTheHomeOfTheCore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("OLLAMA_URL", "http://127.0.0.1:1")
	t.Setenv("UKAR_AI_CONFIG_PATH", filepath.Join("..", "..", "config", "ai-providers.yaml"))
	if _, err := memoryOptionsFromDeps(coreDeps{}); err == nil || !strings.Contains(err.Error(), "Ollama client") {
		t.Fatalf("no client: error = %v", err)
	}
	if _, err := memoryOptionsFromDeps(coreDeps{ollamaClient: ollama.NewClient()}); err == nil || !strings.Contains(err.Error(), "workspace repository") {
		t.Fatalf("no repository: error = %v", err)
	}
	deps := coreDeps{ollamaClient: ollama.NewClient(), wsRepo: postgres.NewPgWorkspaceRepo(nil)}
	opts, err := memoryOptionsFromDeps(deps)
	if err != nil || opts.OllamaURL != "http://127.0.0.1:1" || opts.Home != home || opts.Model != "embeddinggemma-2:latest" || opts.Roots == nil {
		t.Fatalf("options = %+v, error = %v", opts, err)
	}
}

func TestRegisterMemoryAddsBothRoutesOrLogsWhyNot(t *testing.T) {
	t.Setenv("UKAR_AI_CONFIG_PATH", filepath.Join("..", "..", "config", "ai-providers.yaml"))
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	bare := http.NewServeMux()
	registerMemory(coreDeps{logger: logger}, bare)
	for _, p := range []string{auditRoute, rebuildRoute} {
		if code, _, _ := call(bare, p, `{}`, true); code != http.StatusNotFound {
			t.Errorf("%s with no ports: status %d, want 404", p, code)
		}
	}
	if !strings.Contains(logs.String(), "not registered") || !strings.Contains(logs.String(), "Ollama client is nil") {
		t.Fatalf("the log does not say why: %s", logs.String())
	}

	t.Setenv("HOME", t.TempDir())
	full := http.NewServeMux()
	registerMemory(coreDeps{logger: logger, ollamaClient: ollama.NewClient(), wsRepo: postgres.NewPgWorkspaceRepo(nil)}, full)
	for _, p := range []string{auditRoute, rebuildRoute} {
		if code, _, _ := call(full, p, `{}`, false); code != http.StatusBadRequest {
			t.Errorf("%s with the ports: status %d, want 400 (the route exists and wants a workspace)", p, code)
		}
	}
}
