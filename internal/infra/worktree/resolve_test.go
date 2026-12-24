package worktreeinfra_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	worktreeinfra "github.com/samuraisatoshi/ukar/internal/infra/worktree"
)

func initTestRepo(t *testing.T, dir string) {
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

// TestResolveRepoRoot_ValidGitRoot_Used: a GitRoot that exists, is contained
// in Directory, and is its own git toplevel is used as-is.
func TestResolveRepoRoot_ValidGitRoot_Used(t *testing.T) {
	directory := t.TempDir()
	gitRoot := filepath.Join(directory, "checkout")
	if err := os.MkdirAll(gitRoot, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	initTestRepo(t, gitRoot)

	got, err := worktreeinfra.ResolveRepoRoot(gitRoot, directory)
	if err != nil {
		t.Fatalf("ResolveRepoRoot: %v", err)
	}
	if got != gitRoot {
		t.Errorf("got %q, want %q", got, gitRoot)
	}
}

// TestResolveRepoRoot_GitRootDoesNotExist_FailsExplicit
func TestResolveRepoRoot_GitRootDoesNotExist_FailsExplicit(t *testing.T) {
	directory := t.TempDir()
	missing := filepath.Join(directory, "does-not-exist")

	_, err := worktreeinfra.ResolveRepoRoot(missing, directory)
	if err == nil {
		t.Fatal("want error for nonexistent GitRoot, got nil")
	}
	if !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("error %q should mention 'does not exist'", err.Error())
	}
}

// TestResolveRepoRoot_GitRootOutsideDirectory_FailsExplicit
func TestResolveRepoRoot_GitRootOutsideDirectory_FailsExplicit(t *testing.T) {
	directory := t.TempDir()
	outside := t.TempDir() // sibling temp dir, NOT under directory
	initTestRepo(t, outside)

	_, err := worktreeinfra.ResolveRepoRoot(outside, directory)
	if err == nil {
		t.Fatal("want error for GitRoot outside Directory, got nil")
	}
	if !strings.Contains(err.Error(), "not contained within") {
		t.Errorf("error %q should mention containment", err.Error())
	}
}

// TestResolveRepoRoot_GitRootNotToplevel_FailsExplicit: reproduces the
// ancestor-repo-mismatch pattern for GitRoot itself — a directory nested
// inside Directory but not a git repo of its own.
func TestResolveRepoRoot_GitRootNotToplevel_FailsExplicit(t *testing.T) {
	directory := t.TempDir()
	initTestRepo(t, directory) // directory IS a repo — gitRoot below is a subdir of it, not its own repo
	gitRoot := filepath.Join(directory, "not-a-repo-itself")
	if err := os.MkdirAll(gitRoot, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	_, err := worktreeinfra.ResolveRepoRoot(gitRoot, directory)
	if err == nil {
		t.Fatal("want error for GitRoot that is not its own git toplevel, got nil")
	}
}

// TestResolveRepoRoot_LegacyFallback_DirectoryIsToplevel: GitRoot unset,
// Directory IS a valid git toplevel — the common single-checkout case.
func TestResolveRepoRoot_LegacyFallback_DirectoryIsToplevel(t *testing.T) {
	directory := t.TempDir()
	initTestRepo(t, directory)

	got, err := worktreeinfra.ResolveRepoRoot("", directory)
	if err != nil {
		t.Fatalf("ResolveRepoRoot: %v", err)
	}
	if got != directory {
		t.Errorf("got %q, want %q (legacy fallback)", got, directory)
	}
}

// TestResolveRepoRoot_LegacyNoFallback_DirectoryNotToplevel_FailsExplicit:
// GitRoot unset AND Directory is not a git toplevel of its own (e.g. a
// parent folder containing sibling checkouts) — must fail loud, never guess.
func TestResolveRepoRoot_LegacyNoFallback_DirectoryNotToplevel_FailsExplicit(t *testing.T) {
	ancestor := t.TempDir()
	initTestRepo(t, ancestor)
	directory := filepath.Join(ancestor, "container") // not a repo of its own
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	_, err := worktreeinfra.ResolveRepoRoot("", directory)
	if err == nil {
		t.Fatal("want error when GitRoot is unset and Directory is not a git toplevel, got nil")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "register a gitroot") {
		t.Errorf("error %q should name the remediation (register a GitRoot)", err.Error())
	}
}
