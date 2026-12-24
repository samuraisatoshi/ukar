package worktreeinfra

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ResolveRepoRoot determines the actual git repository root to use for
// worktree/dispatch operations from a workspace's GitRoot and Directory
// fields (CD-WORKSPACE-GITROOT-FIELD). The two fields serve different,
// tensioned purposes and are not interchangeable:
//   - Directory is the broad prefix used for workspace.info discovery
//     (FindByDirectoryPrefix) — it may be a parent folder containing
//     sibling git checkouts, not a checkout of its own.
//   - GitRoot is the exact git checkout used for git operations.
//
// Resolution:
//   - gitRoot set: must exist, be contained within directory, and be its own
//     git toplevel (IsGitToplevel) — any violation is a fail-loud error
//     naming the exact problem, never a silent fallback.
//   - gitRoot unset (legacy registration): falls back to directory ONLY if
//     directory is itself a valid git toplevel — the common case where a
//     workspace's Directory already IS its own checkout, so the two fields
//     coincide. Otherwise fails loud instead of guessing, naming the fix.
func ResolveRepoRoot(gitRoot, directory string) (string, error) {
	if gitRoot != "" {
		if _, err := os.Stat(gitRoot); err != nil {
			return "", fmt.Errorf("GitRoot %q does not exist: %w", gitRoot, err)
		}
		if !isContainedIn(gitRoot, directory) {
			return "", fmt.Errorf("GitRoot %q is not contained within Directory %q", gitRoot, directory)
		}
		if err := IsGitToplevel(gitRoot); err != nil {
			return "", fmt.Errorf("GitRoot %v", err)
		}
		return gitRoot, nil
	}
	if err := IsGitToplevel(directory); err != nil {
		return "", fmt.Errorf(
			"workspace has no GitRoot set, and Directory %q is not a git repository root of its own. "+
				"Register a GitRoot that points at the actual git checkout (workspace.register git_root=...): %w",
			directory, err)
	}
	return directory, nil
}

// isContainedIn reports whether child is directory itself or nested under it.
func isContainedIn(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
