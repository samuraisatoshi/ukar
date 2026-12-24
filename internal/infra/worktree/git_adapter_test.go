package worktreeinfra_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	worktreeinfra "github.com/samuraisatoshi/ukar/internal/infra/worktree"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func initRepo(t *testing.T, dir string) {
	t.Helper()
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "config", "user.email", "test@example.com")
	runGit(t, dir, "config", "user.name", "test")
	runGit(t, dir, "commit", "--allow-empty", "-q", "-m", "init")
}

// TestGitAdapter_Add_RealRepoRoot_Succeeds is the unaffected happy path: a
// repoRoot that IS the git toplevel works exactly as before. t.TempDir() on
// macOS is itself a symlink (/var -> /private/var), so this also exercises
// the EvalSymlinks tolerance in assertRepoRootIsToplevel implicitly.
func TestGitAdapter_Add_RealRepoRoot_Succeeds(t *testing.T) {
	repo := t.TempDir()
	initRepo(t, repo)

	a := worktreeinfra.NewGitAdapter()
	path := filepath.Join(t.TempDir(), "wt")
	if err := a.Add(repo, path, "test-branch"); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		t.Errorf("worktree not created at %q: %v", path, err)
	}
}

// TestGitAdapter_Add_NestedInAncestorRepo_RejectsInsteadOfCorrupting
// (CD-WORKTREE-ANCESTOR-REPO-MISMATCH): reproduces the exact live incident —
// repoRoot is a plain subdirectory (no .git of its own) nested inside an
// unrelated ancestor repository. `git -C repoRoot rev-parse --git-dir` climbs
// up and succeeds against the ANCESTOR, so without the toplevel check, Add
// would silently create a worktree of the wrong repository. Add must instead
// return a clear error and create nothing.
func TestGitAdapter_Add_NestedInAncestorRepo_RejectsInsteadOfCorrupting(t *testing.T) {
	ancestor := t.TempDir()
	initRepo(t, ancestor)

	// A plain container directory, NOT a git repo of its own — mirrors a
	// workspace registered at a parent folder containing sibling checkouts.
	container := filepath.Join(ancestor, "container")
	if err := os.MkdirAll(container, 0o755); err != nil {
		t.Fatalf("mkdir container: %v", err)
	}

	a := worktreeinfra.NewGitAdapter()
	path := filepath.Join(t.TempDir(), "wt")
	err := a.Add(container, path, "test-branch")
	if err == nil {
		t.Fatal("Add: want error (repoRoot is not its own git toplevel), got nil")
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Errorf("Add must not create a worktree on rejection; found something at %q", path)
	}
}
