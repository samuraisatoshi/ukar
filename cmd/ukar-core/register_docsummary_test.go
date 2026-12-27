package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	docsummaryhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/docsummary"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// The wiring tests use the real graph of buildDocSummary behind a real mux.
// Only the model, the workspace roots and the cloud switch are fakes. No Ollama and no database.

const (
	dsWorkspace      = "ws-doc-summary"
	dsOverviewAnswer = `{"sentences":["The tool reads a config file.","It writes a report for each run.","It keeps one log for each run."],"when_to_read":"Read it when you edit the config."}`
	dsFitAnswer      = `{"verdict":"partial","ranges":[{"start":1,"end":2}]}`
)

type dsReplyFunc func(inference.CompletionRequest) (string, error)

func dsAnswer(s string) dsReplyFunc {
	return func(inference.CompletionRequest) (string, error) { return s, nil }
}

// dsFakeInference records every request. The mutex keeps the race detector quiet.
type dsFakeInference struct {
	mu    sync.Mutex
	reqs  []inference.CompletionRequest
	reply dsReplyFunc
}

func (f *dsFakeInference) Complete(_ context.Context, req inference.CompletionRequest) (string, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	f.mu.Unlock()
	return f.reply(req)
}

func (f *dsFakeInference) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reqs)
}

func (f *dsFakeInference) request(i int) inference.CompletionRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reqs[i]
}

// dsFakeGroupRoots gives one root for the test workspace and refuses any other id.
type dsFakeGroupRoots struct{ roots []string }

func (g *dsFakeGroupRoots) RootsForWorkspace(_ context.Context, id string) ([]string, error) {
	if id != dsWorkspace {
		return nil, fmt.Errorf("unknown workspace %q", id)
	}
	return g.roots, nil
}

type dsRigOptions struct {
	reply dsReplyFunc
	allow func() (bool, error)
	model string
}

// dsRig is one fresh graph: the cache lives inside the graph, so no case shares a call count.
type dsRig struct {
	t       *testing.T
	root    string
	outside string
	inf     *dsFakeInference
	mux     *http.ServeMux
}

func newDsRig(t *testing.T, o dsRigOptions) *dsRig {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir()) // macOS: /var is a link to /private/var
	if err != nil {
		t.Fatalf("resolve the temp dir: %v", err)
	}
	root, outside := filepath.Join(base, "root"), filepath.Join(base, "outside")
	for _, d := range []string{root, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("make dir %s: %v", d, err)
		}
	}
	if o.reply == nil {
		o.reply = dsAnswer(dsOverviewAnswer)
	}
	if o.allow == nil {
		o.allow = func() (bool, error) { return false, nil }
	}
	if o.model == "" {
		o.model = "test-summary-model"
	}
	inf := &dsFakeInference{reply: o.reply}
	roots, err := docsummaryhttp.NewWorkspaceRoots(&dsFakeGroupRoots{roots: []string{root}})
	if err != nil {
		t.Fatalf("build the workspace roots: %v", err)
	}
	h, err := buildDocSummary(docSummaryOptions{Inference: inf, Roots: roots, AllowCloud: o.allow, ModelName: o.model})
	if err != nil {
		t.Fatalf("build the graph: %v", err)
	}
	mux := http.NewServeMux()
	h.Register(mux)
	return &dsRig{t: t, root: root, outside: outside, inf: inf, mux: mux}
}

func (r *dsRig) write(dir, rel, content string) string {
	r.t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatalf("make dir of %s: %v", p, err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		r.t.Fatalf("write %s: %v", p, err)
	}
	return p
}

func (r *dsRig) post(workspace string, body map[string]string) (int, string) {
	r.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		r.t.Fatalf("encode the request: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/tools/doc.summarize", bytes.NewReader(raw))
	if workspace != "" {
		req.Header.Set("X-Ukar-Workspace", workspace)
	}
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func (r *dsRig) ask(target, typ, need string) (int, string) {
	r.t.Helper()
	body := map[string]string{"target": target, "type": typ}
	if need != "" {
		body["need"] = need
	}
	return r.post(dsWorkspace, body)
}

func (r *dsRig) expect(want int, target, typ, need string) string {
	r.t.Helper()
	status, body := r.ask(target, typ, need)
	if status != want {
		r.t.Fatalf("%s of %q: status = %d, want %d, body = %s", typ, target, status, want, body)
	}
	return body
}

func (r *dsRig) wantCalls(n int) {
	r.t.Helper()
	if got := r.inf.calls(); got != n {
		r.t.Fatalf("model calls = %d, want %d", got, n)
	}
}

type dsBody struct {
	Type       string
	SourceRef  string `json:"source_ref"`
	Model      string
	Text       []string
	WhenToRead string `json:"when_to_read"`
	Ste        struct {
		OK         bool `json:"ok"`
		Violations int
	}
	Sections []struct{ Title, Ref string }
	Verdict  string
	Read     []struct {
		Start, End int
		Ref        string
	}
}

func dsDecode(t *testing.T, body string) dsBody {
	t.Helper()
	var b dsBody
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		t.Fatalf("decode the body %q: %v", body, err)
	}
	return b
}

func TestDocSummaryWiringSectionsMarkdown(t *testing.T) {
	r := newDsRig(t, dsRigOptions{})
	r.write(r.root, "guide.md", "# Title\n\nIntro line.\n\n## Part One\n\nBody text.\n")
	got := dsDecode(t, r.expect(http.StatusOK, "guide.md", "sections", ""))
	if got.Type != "sections" || len(got.Sections) != 2 || got.Sections[0].Title != "Title" || got.Sections[1].Title != "Part One" {
		t.Fatalf("sections = %+v", got)
	}
	if !strings.HasPrefix(got.Sections[0].Ref, "ref:file:guide.md#L1-") || !strings.HasPrefix(got.Sections[1].Ref, "ref:file:guide.md#L5-") {
		t.Fatalf("refs = %q, %q", got.Sections[0].Ref, got.Sections[1].Ref)
	}
	r.wantCalls(0)
}

func TestDocSummaryWiringSectionsGo(t *testing.T) {
	r := newDsRig(t, dsRigOptions{})
	r.write(r.root, "pkg/a.go", "package a\n\n// Hello says hello.\nfunc Hello() string { return \"hello\" }\n\ntype Box struct{}\n")
	got := dsDecode(t, r.expect(http.StatusOK, "pkg/a.go", "sections", ""))
	if len(got.Sections) != 3 || got.Sections[0].Title != "package a" {
		t.Fatalf("sections = %+v", got.Sections)
	}
	if !strings.Contains(got.Sections[1].Title, "Hello") || !strings.Contains(got.Sections[2].Title, "Box") {
		t.Fatalf("titles = %q, %q", got.Sections[1].Title, got.Sections[2].Title)
	}
	r.wantCalls(0)
}

func TestDocSummaryWiringOverview(t *testing.T) {
	r := newDsRig(t, dsRigOptions{})
	r.write(r.root, "docs/guide.md", "# Guide\n\nThe tool reads a config file.\n")
	body := r.expect(http.StatusOK, "docs/guide.md", "overview", "")
	got := dsDecode(t, body)
	if got.Type != "overview" || got.Model != "test-summary-model" || len(got.Text) != 3 || got.WhenToRead == "" {
		t.Fatalf("overview = %+v", got)
	}
	if !strings.Contains(body, `"ste":{"ok":true`) {
		t.Fatalf("the style check is not ok: %s", body)
	}
	r.wantCalls(1)
	if m := r.inf.request(0).Model; m != "test-summary-model" {
		t.Fatalf("the model of the request = %q, want test-summary-model", m)
	}
}

func TestDocSummaryWiringFit(t *testing.T) {
	r := newDsRig(t, dsRigOptions{reply: dsAnswer(dsFitAnswer)})
	r.write(r.root, "notes.md", "# Setup\n\nRun the setup once.\n")
	got := dsDecode(t, r.expect(http.StatusOK, "notes.md", "fit", "How do I set up the tool?"))
	if got.Type != "fit" || got.Verdict != "partial" || len(got.Read) != 1 || got.Read[0].Ref != "ref:file:notes.md#L1-2" {
		t.Fatalf("fit = %+v", got)
	}
	r.wantCalls(1)
}

func TestDocSummaryWiringRefusesSensitiveFile(t *testing.T) {
	r := newDsRig(t, dsRigOptions{})
	r.write(r.root, ".env", "MODE=dev\n")
	for _, target := range []string{".env", "ref:file:.env"} {
		for _, typ := range []string{"overview", "sections"} {
			r.expect(http.StatusForbidden, target, typ, "")
		}
	}
	r.wantCalls(0)
}

func TestDocSummaryWiringMasksSecretsBeforeTheModel(t *testing.T) {
	r := newDsRig(t, dsRigOptions{})
	r.write(r.root, "notes.md", "# Notes\n\nThe service reads its config.\npassword=hunter2\nIt then starts.\n")
	body := r.expect(http.StatusOK, "notes.md", "overview", "")
	r.wantCalls(1)
	req := r.inf.request(0)
	if !strings.Contains(req.Prompt, "[MASKED]") {
		t.Fatalf("the prompt has no [MASKED] mark: %q", req.Prompt)
	}
	if strings.Contains(req.Prompt, "hunter2") || strings.Contains(req.System, "hunter2") || strings.Contains(body, "hunter2") {
		t.Fatal("the secret reached the model or the answer")
	}
}

func TestDocSummaryWiringCachesTheModelAnswer(t *testing.T) {
	r := newDsRig(t, dsRigOptions{})
	r.write(r.root, "guide.md", "# Guide\n\nThe tool reads a config file.\n")
	first := r.expect(http.StatusOK, "guide.md", "overview", "")
	second := r.expect(http.StatusOK, "guide.md", "overview", "")
	if first != second {
		t.Fatalf("the cached answer differs:\n%s\n%s", first, second)
	}
	r.wantCalls(1)
	r.write(r.root, "guide.md", "# Guide\n\nThe tool reads a config files.\n") // one byte more
	r.expect(http.StatusOK, "guide.md", "overview", "")
	r.wantCalls(2)
}

func TestDocSummaryWiringRefusesPathsOutsideTheRoot(t *testing.T) {
	r := newDsRig(t, dsRigOptions{})
	outsideFile := r.write(r.outside, "doc.md", "# Outside\n\nPrivate text.\n")
	if err := os.Symlink(outsideFile, filepath.Join(r.root, "link.md")); err != nil {
		t.Fatalf("make the link: %v", err)
	}
	targets := map[string]string{
		"parent traversal": "../outside/doc.md",
		"absolute path":    outsideFile,
		"link to outside":  "link.md",
	}
	for name, target := range targets {
		t.Run(name, func(t *testing.T) {
			if status, body := r.ask(target, "overview", ""); status != http.StatusForbidden {
				t.Fatalf("status = %d, want 403, body = %s", status, body)
			}
		})
	}
	r.wantCalls(0)
}

func TestDocSummaryWiringClientErrors(t *testing.T) {
	r := newDsRig(t, dsRigOptions{})
	r.write(r.root, "guide.md", "# Guide\n\nText.\n")
	cases := []struct {
		name      string
		workspace string
		body      map[string]string
		want      int
	}{
		{"missing file", dsWorkspace, map[string]string{"target": "none.md", "type": "sections"}, http.StatusNotFound},
		{"no workspace header", "", map[string]string{"target": "guide.md", "type": "sections"}, http.StatusBadRequest},
		{"unknown type", dsWorkspace, map[string]string{"target": "guide.md", "type": "summary"}, http.StatusBadRequest},
		{"fit without need", dsWorkspace, map[string]string{"target": "guide.md", "type": "fit"}, http.StatusBadRequest},
	}
	for _, c := range cases {
		if status, body := r.post(c.workspace, c.body); status != c.want {
			t.Errorf("%s: status = %d, want %d, body = %s", c.name, status, c.want, body)
		}
	}
	r.wantCalls(0)
}

func TestDocSummaryWiringCloudPolicy(t *testing.T) {
	allow := func(v bool) func() (bool, error) { return func() (bool, error) { return v, nil } }
	broken := func() (bool, error) { return false, errors.New("config is broken") }
	cases := []struct {
		name  string
		model string
		allow func() (bool, error)
		want  int
		calls int
	}{
		{"cloud model, switch off", "x-cloud", allow(false), http.StatusForbidden, 0},
		{"cloud model, switch on", "x-cloud", allow(true), http.StatusOK, 1},
		{"cloud model, config error", "x-cloud", broken, http.StatusForbidden, 0},
		{"local model, switch off", "", allow(false), http.StatusOK, 1},
		{"local model, config error", "", broken, http.StatusOK, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newDsRig(t, dsRigOptions{model: c.model, allow: c.allow})
			r.write(r.root, "guide.md", "# Guide\n\nThe tool reads a config file.\n")
			r.expect(c.want, "guide.md", "overview", "")
			r.wantCalls(c.calls)
			if c.calls == 1 && c.model != "" && r.inf.request(0).Model != c.model {
				t.Fatalf("the model of the request = %q, want %q", r.inf.request(0).Model, c.model)
			}
		})
	}
}

func TestDocSummaryWiringCloudSwitchIsReadAtEachCall(t *testing.T) {
	var on atomic.Bool
	r := newDsRig(t, dsRigOptions{model: "x-cloud", allow: func() (bool, error) { return on.Load(), nil }})
	r.write(r.root, "guide.md", "# Guide\n\nThe tool reads a config file.\n")
	r.expect(http.StatusForbidden, "guide.md", "overview", "")
	r.wantCalls(0)
	on.Store(true)
	r.expect(http.StatusOK, "guide.md", "overview", "")
	r.wantCalls(1)
}

func TestDocSummaryWiringModelFailures(t *testing.T) {
	cases := map[string]dsReplyFunc{
		"inference error": func(inference.CompletionRequest) (string, error) { return "", errors.New("ollama is down") },
		"malformed JSON":  dsAnswer("this is not json"),
	}
	calls := map[string]int{"inference error": 1, "malformed JSON": 2}
	for name, reply := range cases {
		t.Run(name, func(t *testing.T) {
			r := newDsRig(t, dsRigOptions{reply: reply})
			r.write(r.root, "guide.md", "# Guide\n\nThe tool reads a config file.\n")
			body := r.expect(http.StatusBadGateway, "guide.md", "overview", "")
			if !strings.Contains(body, "internal error") || strings.Contains(body, "ollama is down") {
				t.Fatalf("the core must hide the detail of a 5xx: %s", body)
			}
			r.wantCalls(calls[name]) // a bad answer gets one retry (2 calls). A failed call gets none (1 call).
		})
	}
}

func TestDocSummaryBuildRejectsBadOptions(t *testing.T) {
	roots, err := docsummaryhttp.NewWorkspaceRoots(&dsFakeGroupRoots{roots: []string{t.TempDir()}})
	if err != nil {
		t.Fatalf("build the workspace roots: %v", err)
	}
	good := docSummaryOptions{
		Inference:  &dsFakeInference{reply: dsAnswer(dsOverviewAnswer)},
		Roots:      roots,
		AllowCloud: func() (bool, error) { return false, nil },
		ModelName:  "test-summary-model",
	}
	if _, err := buildDocSummary(good); err != nil {
		t.Fatalf("good options: %v", err)
	}
	cases := map[string]func(*docSummaryOptions){
		"nil inference":   func(o *docSummaryOptions) { o.Inference = nil },
		"nil roots":       func(o *docSummaryOptions) { o.Roots = nil },
		"nil allow-cloud": func(o *docSummaryOptions) { o.AllowCloud = nil },
		"blank model":     func(o *docSummaryOptions) { o.ModelName = "  " },
	}
	for name, change := range cases {
		opts := good
		change(&opts)
		if h, err := buildDocSummary(opts); err == nil || h != nil {
			t.Errorf("%s: got handlers %v and error %v, want an error", name, h, err)
		}
	}
}

func TestDocSummaryConfigCloudPolicyFailsClosed(t *testing.T) {
	cause := errors.New("read failed")
	err := configCloudPolicy{allowCloud: func() (bool, error) { return true, cause }}.Allow("gemma4:31b-cloud")
	if !errors.Is(err, ds.ErrEgressDenied) || !errors.Is(err, cause) {
		t.Fatalf("error = %v, want ErrEgressDenied that keeps the cause", err)
	}
}

// A local model needs no setting, so a broken config file must not stop it and must not even be read.
func TestDocSummaryConfigCloudPolicyReadsNothingForALocalModel(t *testing.T) {
	reads := 0
	p := configCloudPolicy{allowCloud: func() (bool, error) { reads++; return false, errors.New("read failed") }}
	if err := p.Allow("gemma4:12b-mlx"); err != nil || reads != 0 {
		t.Fatalf("local model: error = %v, config reads = %d, want no error and no read", err, reads)
	}
	if err := p.Allow("gemma4:31b-cloud"); err == nil || reads != 1 {
		t.Fatalf("cloud model: error = %v, config reads = %d, want an error and one read", err, reads)
	}
}

func TestDocSummaryAllowCloudReadsTheConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ukar.yaml")
	if got, err := docSummaryAllowCloud(path); err != nil || got {
		t.Fatalf("missing file: got %v, %v, want false and no error", got, err)
	}
	for _, c := range []struct {
		yaml    string
		want    bool
		wantErr bool
	}{
		{"docsummary_allow_cloud: true\n", true, false},
		{"docsummary_allow_cloud: false\n", false, false},
		{"docsummary_allow_cloud: maybe\n", false, true},
	} {
		if err := os.WriteFile(path, []byte(c.yaml), 0o644); err != nil {
			t.Fatalf("write the config: %v", err)
		}
		got, err := docSummaryAllowCloud(path)
		if got != c.want || (err != nil) != c.wantErr {
			t.Errorf("%q: got %v, %v, want %v, error %v", c.yaml, got, err, c.want, c.wantErr)
		}
	}
}

func dsPostRaw(mux *http.ServeMux, body string) int {
	req := httptest.NewRequest(http.MethodPost, "/tools/doc.summarize", strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Code
}

func TestDocSummaryRegisterSkipsTheRouteWhenADependencyIsMissing(t *testing.T) {
	var logs bytes.Buffer
	mux := http.NewServeMux()
	registerDocSummary(coreDeps{logger: slog.New(slog.NewTextHandler(&logs, nil))}, mux)
	if code := dsPostRaw(mux, "{}"); code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for an unregistered route", code)
	}
	if !strings.Contains(logs.String(), "doc.summarize is not registered") || !strings.Contains(logs.String(), "Ollama client is nil") {
		t.Fatalf("the error was not logged: %q", logs.String())
	}
}

func TestDocSummaryRegisterAddsTheRoute(t *testing.T) {
	t.Setenv("UKAR_AI_CONFIG_PATH", filepath.Join("..", "..", "config", "ai-providers.yaml"))
	t.Setenv("OLLAMA_URL", "http://127.0.0.1:1")
	t.Setenv("UKAR_OLLAMA_CLOUD_FILE", filepath.Join(t.TempDir(), "none"))
	var logs bytes.Buffer
	deps := coreDeps{
		logger:       slog.New(slog.NewTextHandler(&logs, nil)),
		ollamaClient: ollama.NewClient(),
		wsRepo:       postgres.NewPgWorkspaceRepo(nil),
	}
	mux := http.NewServeMux()
	registerDocSummary(deps, mux)
	// A bad JSON body stops in the HTTP adapter: it needs no database and no model.
	if code := dsPostRaw(mux, "{"); code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 from a registered route, logs = %q", code, logs.String())
	}
	if logs.Len() != 0 {
		t.Fatalf("unexpected log: %q", logs.String())
	}
}
