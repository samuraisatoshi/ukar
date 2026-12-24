package kbhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// resolveRootFakeWS is a minimal WorkspaceRepository stub for
// resolveRepoRootFor regression coverage (CD-WORKSPACE-GITROOT-FIELD T04).
type resolveRootFakeWS struct {
	wsdomain.WorkspaceRepository
	ws *wsdomain.Workspace
}

func (f resolveRootFakeWS) FindByID(context.Context, string) (*wsdomain.Workspace, error) {
	if f.ws == nil {
		return nil, wsdomain.ErrNotFound
	}
	return f.ws, nil
}

func initDispatchTestRepo(t *testing.T, dir string) {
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

// TestResolveRepoRootFor_DirectoryIsToplevel_LegacyBehaviorPreserved: the
// common case (Directory itself IS the git checkout, GitRoot unset) must keep
// resolving exactly as before CD-WORKSPACE-GITROOT-FIELD.
func TestResolveRepoRootFor_DirectoryIsToplevel_LegacyBehaviorPreserved(t *testing.T) {
	dir := t.TempDir()
	initDispatchTestRepo(t, dir)

	h := &CardTaskDispatchHandlers{wsRepo: resolveRootFakeWS{ws: &wsdomain.Workspace{Directory: dir}}}
	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.dispatch", nil)

	root, status, err := h.resolveRepoRootFor(req, "WS")
	if err != nil {
		t.Fatalf("resolveRepoRootFor: %v (status %d)", err, status)
	}
	if root != dir {
		t.Errorf("root = %q, want %q", root, dir)
	}
}

// TestResolveRepoRootFor_GitRootSet_UsedOverDirectory: when GitRoot is set it
// takes precedence over Directory (a parent folder with sibling checkouts).
func TestResolveRepoRootFor_GitRootSet_UsedOverDirectory(t *testing.T) {
	directory := t.TempDir()
	gitRoot := filepath.Join(directory, "checkout")
	if err := os.MkdirAll(gitRoot, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	initDispatchTestRepo(t, gitRoot)

	h := &CardTaskDispatchHandlers{wsRepo: resolveRootFakeWS{ws: &wsdomain.Workspace{Directory: directory, GitRoot: gitRoot}}}
	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.dispatch", nil)

	root, status, err := h.resolveRepoRootFor(req, "WS")
	if err != nil {
		t.Fatalf("resolveRepoRootFor: %v (status %d)", err, status)
	}
	if root != gitRoot {
		t.Errorf("root = %q, want %q (GitRoot must win over Directory)", root, gitRoot)
	}
}

// TestResolveRepoRootFor_DirectoryNotToplevel_NoGitRoot_FailsExplicit:
// reproduces the ancestor-repo-mismatch registration (Directory is a parent
// folder containing sibling checkouts, no GitRoot registered) — must fail
// loud (500) instead of silently resolving to the wrong repo.
func TestResolveRepoRootFor_DirectoryNotToplevel_NoGitRoot_FailsExplicit(t *testing.T) {
	ancestor := t.TempDir()
	initDispatchTestRepo(t, ancestor)
	directory := filepath.Join(ancestor, "container")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	h := &CardTaskDispatchHandlers{wsRepo: resolveRootFakeWS{ws: &wsdomain.Workspace{Directory: directory}}}
	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.dispatch", nil)

	_, status, err := h.resolveRepoRootFor(req, "WS")
	if err == nil {
		t.Fatal("resolveRepoRootFor: want error for Directory that is not its own git toplevel, got nil")
	}
	if status != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", status)
	}
}
