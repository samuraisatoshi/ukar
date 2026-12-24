package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// ── stub PTY runner ───────────────────────────────────────────────────────────

type stubPtyRunner struct {
	result *domainpty.PtySessionResult
	err    error
}

func (s *stubPtyRunner) Run(_ context.Context, _ *domainpty.WorkspaceBashInput, _ domainpty.BrokerPublishFn) (*domainpty.PtySessionResult, error) {
	return s.result, s.err
}

// ── stub workspace repo ───────────────────────────────────────────────────────

type stubWsRepo30 struct{}

func (s *stubWsRepo30) FindByID(_ context.Context, _ string) (*workspace.Workspace, error) {
	return nil, nil
}
func (s *stubWsRepo30) FindByDirectory(_ context.Context, _ string) (*workspace.Workspace, error) {
	return nil, nil
}
func (s *stubWsRepo30) List(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (s *stubWsRepo30) Save(_ context.Context, _ *workspace.Workspace) error { return nil }
func (s *stubWsRepo30) Delete(_ context.Context, _ string) error             { return nil }
func (s *stubWsRepo30) DeleteChecked(_ context.Context, _ string, _ bool) (map[string]int, error) {
	return nil, nil
}
func (s *stubWsRepo30) FindGroupMembers(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (s *stubWsRepo30) FindByDirectoryPrefix(_ context.Context, _ string) (*workspace.Workspace, error) {
	return nil, nil
}
func (s *stubWsRepo30) Search(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return nil, nil
}

// ── helper ────────────────────────────────────────────────────────────────────

func newBashServer(runner domainpty.PtyRunnerPort) *httptest.Server {
	uc := appworkspace.NewWorkspaceBashUseCases(runner, &stubWsRepo30{}, nil, nil)
	h := wshttp.NewWorkspaceBashHandlersWithUC(uc)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

func postBash(t *testing.T, srv *httptest.Server, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(srv.URL+"/tools/workspace-bash", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	return resp
}

// ── tests ─────────────────────────────────────────────────────────────────────

func TestEP030SmokeWorkspaceBash(t *testing.T) {
	sha := "abc123"
	excerpt := "error output"
	filePath := "/tmp/ukar-pty-test-123.log"

	t.Run("shell command success returns filePath", func(t *testing.T) {
		runner := &stubPtyRunner{result: &domainpty.PtySessionResult{
			ExitCode: 0, OutputSha256: sha, DurationMs: 10,
			FilePath: filePath, Lines: 1, SizeBytes: 11,
		}}
		srv := newBashServer(runner)
		defer srv.Close()

		resp := postBash(t, srv, map[string]any{"mode": "shell", "command": "echo hello"})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		if out["exitCode"].(float64) != 0 {
			t.Errorf("expected exitCode=0")
		}
		if out["outputSha256"] != sha {
			t.Errorf("expected sha %s, got %v", sha, out["outputSha256"])
		}
		if out["filePath"] != filePath {
			t.Errorf("expected filePath=%s, got %v", filePath, out["filePath"])
		}
		if out["lines"].(float64) != 1 {
			t.Errorf("expected lines=1, got %v", out["lines"])
		}
	})

	t.Run("non-zero exit has diagnosticExcerpt", func(t *testing.T) {
		runner := &stubPtyRunner{result: &domainpty.PtySessionResult{
			ExitCode: 1, OutputSha256: sha, DurationMs: 5,
			FilePath: filePath, DiagnosticExcerpt: &excerpt,
		}}
		srv := newBashServer(runner)
		defer srv.Close()

		resp := postBash(t, srv, map[string]any{"mode": "shell", "command": "false"})
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		if out["exitCode"].(float64) != 1 {
			t.Errorf("expected exitCode=1")
		}
		if out["diagnostic"] != excerpt {
			t.Errorf("expected diagnostic excerpt")
		}
	})

	t.Run("analyze large output sets truncated note without calling Ollama", func(t *testing.T) {
		runner := &stubPtyRunner{result: &domainpty.PtySessionResult{
			ExitCode: 0, OutputSha256: sha, DurationMs: 5,
			FilePath: filePath, Lines: 500, SizeBytes: 9000, // > 8192
		}}
		srv := newBashServer(runner)
		defer srv.Close()

		resp := postBash(t, srv, map[string]any{"mode": "shell", "command": "cat bigfile", "analyze": true})
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		if out["truncated"] == nil {
			t.Errorf("expected truncated note for output > 8 KB")
		}
		if out["analysis"] != nil {
			t.Errorf("analysis should be nil when output > 8 KB")
		}
	})

	t.Run("analyze small output with no Ollama returns unavailable note", func(t *testing.T) {
		runner := &stubPtyRunner{result: &domainpty.PtySessionResult{
			ExitCode: 0, OutputSha256: sha, DurationMs: 5,
			FilePath: filePath, Lines: 3, SizeBytes: 100, // <= 8192
		}}
		srv := newBashServer(runner)
		defer srv.Close()

		resp := postBash(t, srv, map[string]any{"mode": "shell", "command": "echo hi", "analyze": true})
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		// inference is nil (no OLLAMA_URL in test env), so analysis note is set
		if out["analysis"] == nil {
			t.Errorf("expected analysis note when inference unavailable")
		}
		if out["truncated"] != nil {
			t.Errorf("truncated should be nil for output <= 8 KB")
		}
	})

	t.Run("invalid workdir returns 400", func(t *testing.T) {
		runner := &stubPtyRunner{result: &domainpty.PtySessionResult{}}
		srv := newBashServer(runner)
		defer srv.Close()

		dir := "/nonexistent/path/xyz"
		resp := postBash(t, srv, map[string]any{"mode": "shell", "command": "pwd", "workdir": dir})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400 for invalid workdir, got %d", resp.StatusCode)
		}
	})

	t.Run("empty command in shell mode returns 400", func(t *testing.T) {
		runner := &stubPtyRunner{result: &domainpty.PtySessionResult{}}
		srv := newBashServer(runner)
		defer srv.Close()

		resp := postBash(t, srv, map[string]any{"mode": "shell", "command": "   "})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400 for empty command, got %d", resp.StatusCode)
		}
	})

	t.Run("claude-code mode without prompt returns 400", func(t *testing.T) {
		runner := &stubPtyRunner{result: &domainpty.PtySessionResult{}}
		srv := newBashServer(runner)
		defer srv.Close()

		resp := postBash(t, srv, map[string]any{"mode": "claude-code"})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400 for missing prompt, got %d", resp.StatusCode)
		}
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		if !strings.Contains(out["error"].(string), "prompt") {
			t.Errorf("error should mention prompt, got: %v", out["error"])
		}
	})

	_ = excerpt
	_ = sha
}
