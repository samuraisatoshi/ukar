
// Package vaultgit implements a git-backed backup committer for vault_compress's
// apply stage (CT-COMPRESS-2, AC4): before overwriting a vault document with
// its compressed text, the document's CURRENT content is committed to git so
// the change is always revertible.
//
// Commits are scoped to the single document path being applied via `git
// commit --only -- <path>`, regardless of whatever else is staged or dirty
// elsewhere in the working tree — the vault typically lives inside the same
// repository as ukar-core itself, and other sessions/agents may have unrelated
// in-progress changes checked out concurrently. A bare `git add -A` would
// sweep those in; `--only` with an explicit pathspec commits exactly the one
// path and touches nothing else in the index.
package vaultgit

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// GitBackupCommitter commits the current on-disk content of a single vault
// document, scoped to that document's path, before the caller overwrites it.
type GitBackupCommitter struct {
	vaultRoot string // absolute path to the vault base (FilesystemVaultRepository's basePath)
	repoRoot  string // absolute path to the git repo root containing vaultRoot
}

// NewGitBackupCommitter resolves the git repository root containing vaultRoot
// (via `git rev-parse --show-toplevel`) and returns a ready committer. Fails
// fast if vaultRoot is not inside a git working tree — CommitBackup would be
// unable to do anything useful without one.
func NewGitBackupCommitter(ctx context.Context, vaultRoot string) (*GitBackupCommitter, error) {
	abs, err := filepath.Abs(vaultRoot)
	if err != nil {
		return nil, fmt.Errorf("vaultgit: invalid vault root: %w", err)
	}
	cmd := exec.CommandContext(ctx, "git", "-C", abs, "rev-parse", "--show-toplevel")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("vaultgit: %s is not inside a git working tree: %w", abs, err)
	}
	return &GitBackupCommitter{vaultRoot: abs, repoRoot: strings.TrimSpace(string(out))}, nil
}

// CommitBackup commits the CURRENT on-disk content of docRelPath (vault-
// relative) with message, touching only that path in the index. A no-op
// (nil error) when the file has no pending changes since the last commit —
// applying the same proposal twice, or backing up a file already committed
// by a prior run, is never an error.
func (g *GitBackupCommitter) CommitBackup(ctx context.Context, docRelPath, message string) error {
	absDoc := filepath.Join(g.vaultRoot, docRelPath)
	repoRelPath, err := filepath.Rel(g.repoRoot, absDoc)
	if err != nil {
		return fmt.Errorf("vaultgit: %s is not under repo root %s: %w", absDoc, g.repoRoot, err)
	}

	addCmd := exec.CommandContext(ctx, "git", "add", "--", repoRelPath)
	addCmd.Dir = g.repoRoot
	if out, err := addCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("vaultgit: git add %s: %w: %s", repoRelPath, err, strings.TrimSpace(string(out)))
	}

	commitCmd := exec.CommandContext(ctx, "git", "commit", "--only", "-m", message, "--", repoRelPath)
	commitCmd.Dir = g.repoRoot
	out, err := commitCmd.CombinedOutput()
	if err != nil {
		// A pre-write backup of an unchanged path is a legitimate no-op: the
		// path's current content is already in git (baseline). git's exit-1
		// message for that varies by tree state ("nothing to commit",
		// "nothing added to commit", "no changes added to commit"), so instead
		// of string-matching we check objectively: if the path has no pending
		// changes, the backup goal is already satisfied.
		statusCmd := exec.CommandContext(ctx, "git", "status", "--porcelain", "--", repoRelPath)
		statusCmd.Dir = g.repoRoot
		if st, stErr := statusCmd.CombinedOutput(); stErr == nil && len(strings.TrimSpace(string(st))) == 0 {
			return nil
		}
		return fmt.Errorf("vaultgit: git commit %s: %w: %s", repoRelPath, err, strings.TrimSpace(string(out)))
	}
	return nil
}

