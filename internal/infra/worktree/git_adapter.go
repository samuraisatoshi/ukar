package worktreeinfra

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/worktree"
)

// GitAdapter implements worktree.GitWorktreePort via the git CLI (os/exec, no shell).
type GitAdapter struct{}

// NewGitAdapter returns a GitAdapter.
func NewGitAdapter() *GitAdapter { return &GitAdapter{} }

func (a *GitAdapter) Add(repoRoot, path, branch string) error {
	if err := IsGitToplevel(repoRoot); err != nil {
		return err
	}
	// Try to create worktree with new branch first; if branch exists, use it.
	cmd := exec.Command("git", "-C", repoRoot, "worktree", "add", "-B", branch, path)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git worktree add: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// IsGitToplevel guards against git's ancestor-climbing behavior:
// `git -C dir rev-parse --git-dir` succeeds even when dir is merely NESTED
// inside an unrelated ancestor repository's tree, not a checkout of its own
// (e.g. a workspace registered with a parent/container directory that itself
// has no .git — CD-WORKTREE-ANCESTOR-REPO-MISMATCH). Without this check,
// `git worktree add` would silently create a worktree of that WRONG ancestor
// repo — missing every file of the intended project (reported live: a
// worktree lacking go.mod and obsidian_vault because git resolved an
// unrelated repo two levels up).
//
// Both sides are resolved via filepath.EvalSymlinks before comparing (falling
// back to the unresolved value if resolution fails — e.g. dir doesn't exist
// yet) so a symlinked repoRoot (t.TempDir() on macOS is /var -> /private/var)
// still compares equal to git's own (already-resolved) --show-toplevel
// output — this only rejects a GENUINELY different repository, never a
// same-repo path that merely differs by an unresolved symlink component.
// Exported so it can also gate workspace GitRoot registration/resolution
// (CD-WORKSPACE-GITROOT-FIELD, see ResolveRepoRoot in resolve.go).
func IsGitToplevel(repoRoot string) error {
	cmd := exec.Command("git", "-C", repoRoot, "rev-parse", "--show-toplevel")
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("%q is not a git repository", repoRoot)
	}
	toplevel := strings.TrimSpace(string(out))

	resolvedRoot := repoRoot
	if r, rerr := filepath.EvalSymlinks(repoRoot); rerr == nil {
		resolvedRoot = r
	}
	resolvedTop := toplevel
	if t, terr := filepath.EvalSymlinks(toplevel); terr == nil {
		resolvedTop = t
	}
	if resolvedRoot != resolvedTop {
		return fmt.Errorf(
			"%q is not a git repository root. Git resolved a DIFFERENT repository rooted at %q. "+
				"This directory is nested inside the tree of another repository. "+
				"Register the actual git checkout directory of the workspace, not a parent folder",
			repoRoot, toplevel)
	}
	return nil
}

func (a *GitAdapter) Remove(repoRoot, path string) error {
	cmd := exec.Command("git", "-C", repoRoot, "worktree", "remove", "--force", path)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		// Treat "not a worktree" as idempotent success.
		if strings.Contains(msg, "is not a working tree") || strings.Contains(msg, "not a worktree") {
			return nil
		}
		return fmt.Errorf("git worktree remove: %s", msg)
	}
	return nil
}

func (a *GitAdapter) List(repoRoot string) ([]worktree.WorktreeRecord, error) {
	cmd := exec.Command("git", "-C", repoRoot, "worktree", "list", "--porcelain")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git worktree list: %w", err)
	}
	return parseWorktreeList(string(out), repoRoot), nil
}

func (a *GitAdapter) DeleteBranch(repoRoot, branch string) error {
	cmd := exec.Command("git", "-C", repoRoot, "branch", "-D", branch)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if strings.Contains(msg, "not found") || strings.Contains(msg, "error: branch") {
			return nil
		}
		return fmt.Errorf("git branch -D: %s", msg)
	}
	return nil
}

// parseWorktreeList parses `git worktree list --porcelain` output.
func parseWorktreeList(output, repoRoot string) []worktree.WorktreeRecord {
	var records []worktree.WorktreeRecord
	var current worktree.WorktreeRecord
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "worktree "):
			current = worktree.WorktreeRecord{Path: strings.TrimPrefix(line, "worktree ")}
		case strings.HasPrefix(line, "branch refs/heads/"):
			current.Branch = strings.TrimPrefix(line, "branch refs/heads/")
		case line == "":
			if current.Path != "" && current.Path != repoRoot {
				current.CardID = filepath.Base(current.Path)
				records = append(records, current)
				current = worktree.WorktreeRecord{}
			}
		}
	}
	return records
}
