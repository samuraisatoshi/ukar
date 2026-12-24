package wshttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// gitRootFakeRepo is a minimal in-memory WorkspaceRepository for exercising
// handleRegister's optional git_root field over real HTTP (CD-WORKSPACE-
// GITROOT-FIELD T03).
type gitRootFakeRepo struct {
	byID map[string]*workspace.Workspace
}

func newGitRootFakeRepo() *gitRootFakeRepo {
	return &gitRootFakeRepo{byID: map[string]*workspace.Workspace{}}
}

func (r *gitRootFakeRepo) FindByID(_ context.Context, id string) (*workspace.Workspace, error) {
	w, ok := r.byID[id]
	if !ok {
		return nil, workspace.ErrNotFound
	}
	return w, nil
}
func (r *gitRootFakeRepo) FindByDirectory(context.Context, string) (*workspace.Workspace, error) {
	return nil, workspace.ErrNotFound
}
func (r *gitRootFakeRepo) FindByDirectoryPrefix(context.Context, string) (*workspace.Workspace, error) {
	return nil, workspace.ErrNotFound
}
func (r *gitRootFakeRepo) List(context.Context, string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (r *gitRootFakeRepo) Save(_ context.Context, w *workspace.Workspace) error {
	r.byID[w.ID.String()] = w
	return nil
}
func (r *gitRootFakeRepo) Delete(_ context.Context, id string) error {
	delete(r.byID, id)
	return nil
}
func (r *gitRootFakeRepo) DeleteChecked(_ context.Context, _ string, _ bool) (map[string]int, error) {
	return nil, nil
}
func (r *gitRootFakeRepo) FindGroupMembers(context.Context, string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (r *gitRootFakeRepo) Search(context.Context, string) ([]*workspace.Workspace, error) {
	return nil, nil
}

func initGitRootRepoDir(t *testing.T, dir string) {
	t.Helper()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "test")
	run("commit", "--allow-empty", "-q", "-m", "init")
}

func doRegister(t *testing.T, h *wshttp.WorkspaceHandlers, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/tools/workspace.register", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.Register(mux)
	mux.ServeHTTP(rec, req)
	return rec
}

func doUpdate(t *testing.T, h *wshttp.WorkspaceHandlers, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/tools/workspace.update", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.Register(mux)
	mux.ServeHTTP(rec, req)
	return rec
}

// TestHandleRegister_ValidGitRoot_Accepted: a git_root that is its own valid
// toplevel and lives inside directory is accepted and echoed back.
func TestHandleRegister_ValidGitRoot_Accepted(t *testing.T) {
	directory := t.TempDir()
	gitRoot := filepath.Join(directory, "checkout")
	if err := os.MkdirAll(gitRoot, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	initGitRootRepoDir(t, gitRoot)

	svc := appworkspace.NewWorkspaceService(newGitRootFakeRepo(), nil)
	h := wshttp.NewWorkspaceHandlers(svc, nil)

	rec := doRegister(t, h, map[string]any{
		"id": "WS-HTTP-A", "name": "WS-HTTP-A", "directory": directory, "gitRoot": gitRoot,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got workspace.Workspace
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.GitRoot != gitRoot {
		t.Errorf("GitRoot = %q, want %q", got.GitRoot, gitRoot)
	}
}

// TestHandleRegister_InvalidGitRoot_Returns400: a git_root that isn't its own
// git toplevel is rejected with a clear 400, not silently accepted.
func TestHandleRegister_InvalidGitRoot_Returns400(t *testing.T) {
	directory := t.TempDir()
	initGitRootRepoDir(t, directory) // directory itself is a repo
	notARepo := filepath.Join(directory, "not-a-repo")
	if err := os.MkdirAll(notARepo, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	svc := appworkspace.NewWorkspaceService(newGitRootFakeRepo(), nil)
	h := wshttp.NewWorkspaceHandlers(svc, nil)

	rec := doRegister(t, h, map[string]any{
		"id": "WS-HTTP-B", "name": "WS-HTTP-B", "directory": directory, "gitRoot": notARepo,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
}

// TestHandleRegister_NoGitRoot_NoOp: omitting git_root entirely still
// registers successfully and leaves GitRoot empty (legacy behavior preserved).
func TestHandleRegister_NoGitRoot_NoOp(t *testing.T) {
	directory := t.TempDir()
	initGitRootRepoDir(t, directory)

	svc := appworkspace.NewWorkspaceService(newGitRootFakeRepo(), nil)
	h := wshttp.NewWorkspaceHandlers(svc, nil)

	rec := doRegister(t, h, map[string]any{
		"id": "WS-HTTP-C", "name": "WS-HTTP-C", "directory": directory,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got workspace.Workspace
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.GitRoot != "" {
		t.Errorf("GitRoot = %q, want empty when omitted", got.GitRoot)
	}
}

func TestHandleUpdate_ValidGitRoot_Accepted(t *testing.T) {
	directory := t.TempDir()
	gitRoot := filepath.Join(directory, "checkout")
	if err := os.MkdirAll(gitRoot, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	initGitRootRepoDir(t, gitRoot)

	repo := newGitRootFakeRepo()
	if err := repo.Save(context.Background(), &workspace.Workspace{
		ID: workspace.MustWorkspaceID("WS-HTTP-D"), Name: "WS-HTTP-D", Directory: directory,
	}); err != nil {
		t.Fatal(err)
	}
	h := wshttp.NewWorkspaceHandlers(appworkspace.NewWorkspaceService(repo, nil), nil)
	rec := doUpdate(t, h, map[string]any{"id": "WS-HTTP-D", "gitRoot": gitRoot})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if got := repo.byID["WS-HTTP-D"].GitRoot; got != gitRoot {
		t.Errorf("GitRoot = %q, want %q", got, gitRoot)
	}
}
