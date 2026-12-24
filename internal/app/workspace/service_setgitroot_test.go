package workspace_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
)

func initGitRootTestRepo(t *testing.T, dir string) {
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

// TestSetGitRoot_ValidCheckout_Persists (CD-WORKSPACE-GITROOT-FIELD): a
// GitRoot that exists, is contained in Directory, and is its own git
// toplevel is validated and persisted.
func TestSetGitRoot_ValidCheckout_Persists(t *testing.T) {
	directory := t.TempDir()
	gitRoot := filepath.Join(directory, "checkout")
	if err := os.MkdirAll(gitRoot, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	initGitRootTestRepo(t, gitRoot)

	repo := newGetInfoRepo(t, "WS-A", directory)
	svc := appworkspace.NewWorkspaceService(repo, nil)

	got, err := svc.SetGitRoot(context.Background(), "WS-A", gitRoot)
	if err != nil {
		t.Fatalf("SetGitRoot: %v", err)
	}
	if got.GitRoot != gitRoot {
		t.Errorf("GitRoot = %q, want %q", got.GitRoot, gitRoot)
	}

	// Persisted — a fresh read confirms it, not just the returned value.
	reloaded, err := repo.FindByID(context.Background(), "WS-A")
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if reloaded.GitRoot != gitRoot {
		t.Errorf("persisted GitRoot = %q, want %q", reloaded.GitRoot, gitRoot)
	}
}

// TestSetGitRoot_InvalidCheckout_RejectedBeforePersisting: an invalid GitRoot
// (not its own git toplevel) is rejected — and does NOT get persisted, so a
// bad value never lingers to be discovered later as a broken worktree.
func TestSetGitRoot_InvalidCheckout_RejectedBeforePersisting(t *testing.T) {
	directory := t.TempDir()
	initGitRootTestRepo(t, directory) // directory itself is a repo
	notARepo := filepath.Join(directory, "not-a-repo")
	if err := os.MkdirAll(notARepo, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	repo := newGetInfoRepo(t, "WS-B", directory)
	svc := appworkspace.NewWorkspaceService(repo, nil)

	if _, err := svc.SetGitRoot(context.Background(), "WS-B", notARepo); err == nil {
		t.Fatal("SetGitRoot: want error for a GitRoot that is not its own git toplevel, got nil")
	}

	reloaded, err := repo.FindByID(context.Background(), "WS-B")
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if reloaded.GitRoot != "" {
		t.Errorf("GitRoot must not be persisted on validation failure; got %q", reloaded.GitRoot)
	}
}

// TestSetGitRoot_EmptyString_Clears: passing "" clears a previously-set GitRoot.
func TestSetGitRoot_EmptyString_Clears(t *testing.T) {
	directory := t.TempDir()
	gitRoot := filepath.Join(directory, "checkout")
	if err := os.MkdirAll(gitRoot, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	initGitRootTestRepo(t, gitRoot)

	repo := newGetInfoRepo(t, "WS-C", directory)
	svc := appworkspace.NewWorkspaceService(repo, nil)

	if _, err := svc.SetGitRoot(context.Background(), "WS-C", gitRoot); err != nil {
		t.Fatalf("SetGitRoot(set): %v", err)
	}
	got, err := svc.SetGitRoot(context.Background(), "WS-C", "")
	if err != nil {
		t.Fatalf("SetGitRoot(clear): %v", err)
	}
	if got.GitRoot != "" {
		t.Errorf("GitRoot = %q, want empty after clearing", got.GitRoot)
	}
}
