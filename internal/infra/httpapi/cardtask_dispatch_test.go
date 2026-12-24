// Package httpapi_test — unit tests for CardTaskDispatchHandlers (CD-710).
// Tests verify that repoRoot is resolved per-request from the effective workspace
// (X-Ukar-Workspace header → WorkspaceRepository → ws.Directory) rather than
// captured once at boot.
//
// Most tests here never invoke real git: the CardTask repository stub returns
// tasks in states that cause the DispatchService to error before reaching
// worktree.Provision. TestCardTaskDispatch_ForeignWorkspace_IgnoresAbsoluteBaseDirOverride
// is the exception — it uses a StatusReady task and a real temp git repo to
// verify the actual provisioned path (CD-WORKTREE-BASEDIR-CROSS-WORKSPACE-LEAK).
package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	ctdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ---------------------------------------------------------------------------
// Stubs
// ---------------------------------------------------------------------------

// fakeDispatchCardTaskRepo returns a task whose status is StatusDraft so that
// DispatchService.Dispatch returns ErrInvalidTransition before calling
// worktree.Provision — no real git is invoked.
type fakeDispatchCardTaskRepo struct {
	task ctdomain.CardTask
}

func (f *fakeDispatchCardTaskRepo) Get(_ context.Context, _ string) (ctdomain.CardTask, error) {
	return f.task, nil
}

func (f *fakeDispatchCardTaskRepo) Save(_ context.Context, _ ctdomain.CardTask) error   { return nil }
func (f *fakeDispatchCardTaskRepo) Update(_ context.Context, _ ctdomain.CardTask) error { return nil }
func (f *fakeDispatchCardTaskRepo) ListByCard(_ context.Context, _ string) ([]ctdomain.CardTask, error) {
	return nil, nil
}
func (f *fakeDispatchCardTaskRepo) ListByStatus(_ context.Context, _ ctdomain.TaskStatus) ([]ctdomain.CardTask, error) {
	return nil, nil
}
func (f *fakeDispatchCardTaskRepo) Delete(_ context.Context, _ string) error { return nil }
func (f *fakeDispatchCardTaskRepo) AllValidated(_ context.Context, _ string) (bool, error) {
	return false, nil
}

// fakeDispatchWsRepo is a WorkspaceRepository stub for dispatch handler tests.
// It is separate from fakeWsRepo in worktree_authz_test.go to avoid naming
// conflicts (both live in httpapi_test but fakeWsRepo is already declared there).
type fakeDispatchWsRepo struct {
	workspaces map[string]*wsdomain.Workspace
}

func (f *fakeDispatchWsRepo) FindByID(_ context.Context, id string) (*wsdomain.Workspace, error) {
	ws := f.workspaces[id]
	return ws, nil
}
func (f *fakeDispatchWsRepo) FindByDirectory(_ context.Context, _ string) (*wsdomain.Workspace, error) {
	return nil, nil
}
func (f *fakeDispatchWsRepo) List(_ context.Context, _ string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}
func (f *fakeDispatchWsRepo) Save(_ context.Context, _ *wsdomain.Workspace) error { return nil }
func (f *fakeDispatchWsRepo) Delete(_ context.Context, _ string) error            { return nil }
func (f *fakeDispatchWsRepo) DeleteChecked(_ context.Context, _ string, _ bool) (map[string]int, error) {
	return nil, nil
}
func (f *fakeDispatchWsRepo) FindGroupMembers(_ context.Context, _ string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}
func (f *fakeDispatchWsRepo) FindByDirectoryPrefix(_ context.Context, _ string) (*wsdomain.Workspace, error) {
	return nil, nil
}
func (f *fakeDispatchWsRepo) Search(_ context.Context, _ string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// draftTask returns a CardTask in StatusDraft (cannot be dispatched).
// DispatchService.Dispatch rejects it before calling worktree.Provision —
// no git runs.
func draftTask() ctdomain.CardTask {
	return ctdomain.CardTask{
		ID:     "CT-DRAFT",
		CardID: "CD-001",
		Status: ctdomain.StatusDraft,
		Contract: ctdomain.TaskContract{
			TaskID:      "CT-DRAFT",
			CardID:      "CD-001",
			CardSummary: "test task",
		},
		CreatedAt: time.Now(),
	}
}

// postDispatch sends POST /tools/cardtask.dispatch with the given task ID and
// optional X-Ukar-Workspace header to the test server.
func postDispatch(t *testing.T, srv *httptest.Server, taskID, wsHeader string) *http.Response {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"id": taskID})
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/tools/cardtask.dispatch",
		bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if wsHeader != "" {
		req.Header.Set("X-Ukar-Workspace", wsHeader)
	}
	resp, httpErr := http.DefaultClient.Do(req)
	if httpErr != nil {
		t.Fatalf("POST dispatch: %v", httpErr)
	}
	return resp
}

// newDispatchServer builds a test HTTP server backed by CardTaskDispatchHandlers.
func newDispatchServer(t *testing.T, ctRepo ctdomain.CardTaskRepository, wsRepo wsdomain.WorkspaceRepository) *httptest.Server {
	t.Helper()
	h := httpapi.NewCardTaskDispatchHandlers(func(string) ctdomain.CardTaskRepository { return ctRepo }, wsRepo)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

// readBody reads the response body as a plain string (writeError writes text/plain).
func readBody(t *testing.T, r *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(b)
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

// TestCardTaskDispatch_ResolveRepoRootFromWorkspace verifies that when
// X-Ukar-Workspace: WS-B is set and the workspace repo returns a workspace with
// Directory="/tmp/ws-b-repo", the handler resolves past the workspace check
// (no 404 / no "no directory" 400) and only fails later due to the task not
// being in "ready" state. This proves repoRoot was resolved from the workspace.
func TestCardTaskDispatch_ResolveRepoRootFromWorkspace(t *testing.T) {
	wsB := &wsdomain.Workspace{
		ID:        wsdomain.MustWorkspaceID("WS-B"),
		Name:      "ws-b",
		Directory: "/tmp/ws-b-repo",
		Status:    wsdomain.StatusActive,
	}
	wsRepo := &fakeDispatchWsRepo{
		workspaces: map[string]*wsdomain.Workspace{"WS-B": wsB},
	}
	ctRepo := &fakeDispatchCardTaskRepo{task: draftTask()}

	srv := newDispatchServer(t, ctRepo, wsRepo)
	defer srv.Close()

	resp := postDispatch(t, srv, "CT-DRAFT", "WS-B")
	defer resp.Body.Close()
	body := readBody(t, resp)

	// Must NOT be a workspace-resolution error (404 or "no directory" 400).
	if resp.StatusCode == http.StatusNotFound {
		t.Errorf("got 404: workspace WS-B was not found — repoRoot resolution failed; body=%q", body)
	}
	if strings.Contains(body, "no directory") {
		t.Errorf("got 'no directory' error — workspace directory was not set; body=%q", body)
	}
	if strings.Contains(body, "not found") && strings.Contains(body, "WS-B") {
		t.Errorf("got workspace-not-found error; body=%q", body)
	}
	// The response must be a task-layer error (past workspace resolution).
	// Any of: 422 (invalid-transition), 500 (internal — task not ready string),
	// or a domain error. All of these prove workspace resolution succeeded.
	t.Logf("status=%d body=%q (workspace resolved; error is past repoRoot stage)", resp.StatusCode, body)
}

// TestCardTaskDispatch_UnknownWorkspace verifies that when X-Ukar-Workspace is set
// to an ID that is not in the workspace repository, the handler returns 404.
func TestCardTaskDispatch_UnknownWorkspace(t *testing.T) {
	wsRepo := &fakeDispatchWsRepo{
		workspaces: map[string]*wsdomain.Workspace{}, // empty — no workspaces registered
	}
	ctRepo := &fakeDispatchCardTaskRepo{task: draftTask()}

	srv := newDispatchServer(t, ctRepo, wsRepo)
	defer srv.Close()

	resp := postDispatch(t, srv, "CT-DRAFT", "WS-UNKNOWN")
	defer resp.Body.Close()
	body := readBody(t, resp)

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown workspace: want 404, got %d; body=%q", resp.StatusCode, body)
	}
	if !strings.Contains(body, "WS-UNKNOWN") {
		t.Errorf("error message should mention the workspace ID %q; got %q", "WS-UNKNOWN", body)
	}
}

// TestCardTaskDispatch_NoDirectory verifies that when the workspace is found but
// its Directory is empty, the handler returns 400.
func TestCardTaskDispatch_NoDirectory(t *testing.T) {
	wsNoDir := &wsdomain.Workspace{
		ID:        wsdomain.MustWorkspaceID("WS-NODIR"),
		Name:      "ws-nodir",
		Directory: "", // no directory registered
		Status:    wsdomain.StatusActive,
	}
	wsRepo := &fakeDispatchWsRepo{
		workspaces: map[string]*wsdomain.Workspace{"WS-NODIR": wsNoDir},
	}
	ctRepo := &fakeDispatchCardTaskRepo{task: draftTask()}

	srv := newDispatchServer(t, ctRepo, wsRepo)
	defer srv.Close()

	resp := postDispatch(t, srv, "CT-DRAFT", "WS-NODIR")
	defer resp.Body.Close()
	body := readBody(t, resp)

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("no directory: want 400, got %d; body=%q", resp.StatusCode, body)
	}
	if !strings.Contains(body, "no directory") {
		t.Errorf("error message should mention 'no directory'; got %q", body)
	}
}

// TestCardTaskDispatch_MissingID verifies that omitting the task ID returns 400.
func TestCardTaskDispatch_MissingID(t *testing.T) {
	srv := newDispatchServer(t, &fakeDispatchCardTaskRepo{task: draftTask()}, &fakeDispatchWsRepo{})
	defer srv.Close()

	body := bytes.NewReader([]byte(`{}`)) // no "id" field
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/tools/cardtask.dispatch", body)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("missing id: want 400, got %d", resp.StatusCode)
	}
}

// readyTask returns a CardTask in StatusReady with no dependencies, so
// DispatchService.Dispatch proceeds all the way to worktree.Provision.
func readyTask() ctdomain.CardTask {
	return ctdomain.CardTask{
		ID:     "CT-READY",
		CardID: "CD-BASEDIR-LEAK",
		Status: ctdomain.StatusReady,
		Contract: ctdomain.TaskContract{
			TaskID:      "CT-READY",
			CardID:      "CD-BASEDIR-LEAK",
			CardSummary: "test task",
		},
		CreatedAt: time.Now(),
	}
}

// TestCardTaskDispatch_ForeignWorkspace_IgnoresAbsoluteBaseDirOverride
// (CD-WORKTREE-BASEDIR-CROSS-WORKSPACE-LEAK): dispatching into a foreign
// workspace's repo must provision the worktree under THAT repo, never under
// this process's own absolute WORKTREE_BASE_PATH override.
func TestCardTaskDispatch_ForeignWorkspace_IgnoresAbsoluteBaseDirOverride(t *testing.T) {
	foreignRepo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", foreignRepo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-q")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "test")
	runGit("commit", "--allow-empty", "-q", "-m", "init")

	ownAbsoluteOverride := t.TempDir()
	t.Setenv("WORKTREE_BASE_PATH", ownAbsoluteOverride)

	wsRepo := &fakeDispatchWsRepo{workspaces: map[string]*wsdomain.Workspace{
		"WS-FOREIGN": {ID: wsdomain.MustWorkspaceID("WS-FOREIGN"), Directory: foreignRepo, Status: wsdomain.StatusActive},
	}}
	ctRepo := &fakeDispatchCardTaskRepo{task: readyTask()}
	srv := newDispatchServer(t, ctRepo, wsRepo)
	defer srv.Close()

	resp := postDispatch(t, srv, "CT-READY", "WS-FOREIGN")
	defer resp.Body.Close()
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dispatch: want 200, got %d; body=%q", resp.StatusCode, body)
	}
	var result struct {
		WorktreePath string `json:"worktree_path"`
	}
	if err := json.Unmarshal([]byte(body), &result); err != nil {
		t.Fatalf("decode response: %v; body=%q", err, body)
	}
	if !strings.HasPrefix(result.WorktreePath, foreignRepo) {
		t.Errorf("worktree_path %q must be under the foreign repo %q, not the process's own WORKTREE_BASE_PATH override %q",
			result.WorktreePath, foreignRepo, ownAbsoluteOverride)
	}
	if strings.HasPrefix(result.WorktreePath, ownAbsoluteOverride) {
		t.Errorf("worktree_path %q leaked into this process's own absolute override %q — CD-WORKTREE-BASEDIR-CROSS-WORKSPACE-LEAK regression",
			result.WorktreePath, ownAbsoluteOverride)
	}
}
