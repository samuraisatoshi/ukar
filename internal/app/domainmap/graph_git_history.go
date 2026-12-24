package dmapp

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
)

// errGitPathOutsideRepo is returned when a node's package path would resolve
// outside repoRoot — same confinement discipline as raghttp.confineRoot
// (EP-DOMAINMAP-MULTI-ROOT / ROOTS-HARDENING), reimplemented locally because
// app-layer code must not import the infra httpapi package (layering).
var errGitPathOutsideRepo = errors.New("domainmap: git path escapes repo root")

// GitHistoryOptions configures GitHistoryService.Annotate.
type GitHistoryOptions struct {
	// MaxCommitsPerNode caps commits kept per node, most recent first.
	// Default 30.
	MaxCommitsPerNode int
}

// NewGitHistoryOptions returns opts with zero fields replaced by defaults.
func NewGitHistoryOptions(opts GitHistoryOptions) GitHistoryOptions {
	if opts.MaxCommitsPerNode <= 0 {
		opts.MaxCommitsPerNode = 30
	}
	return opts
}

// GitLogRunner runs `git log` for one package path under repoRoot and
// returns its raw stdout. The default implementation (execGitLog) shells
// out via os/exec with an argv array — never a concatenated shell string.
// Tests inject a fake to avoid depending on a real git repository.
type GitLogRunner func(ctx context.Context, repoRoot, pkgPath string) ([]byte, error)

// GitHistoryService collects per-node commit history for the graph export.
type GitHistoryService struct {
	runner GitLogRunner
}

// NewGitHistoryService returns a GitHistoryService. A nil runner defaults to
// execGitLog (a real `git log` via os/exec).
func NewGitHistoryService(runner GitLogRunner) *GitHistoryService {
	if runner == nil {
		runner = execGitLog
	}
	return &GitHistoryService{runner: runner}
}

// Annotate returns a copy of nodes with Git populated from `git log` scoped
// to each node's package directory under repoRoot. A node whose path would
// escape repoRoot, or whose git invocation fails for ANY reason (no git
// repository, git absent from PATH, ...), simply keeps Git == nil — this
// never aborts the export, and an empty repoRoot (no git repo resolved for
// the workspace) leaves every node's Git nil without even attempting a
// call. Never mutates nodes.
func (s *GitHistoryService) Annotate(ctx context.Context, repoRoot string, nodes []GraphNode, opts GitHistoryOptions) []GraphNode {
	opts = NewGitHistoryOptions(opts)

	out := make([]GraphNode, len(nodes))
	if repoRoot == "" {
		copy(out, nodes)
		return out
	}

	for i, n := range nodes {
		if _, err := confineToRepo(repoRoot, n.Pkg); err != nil {
			out[i] = n
			continue
		}
		raw, err := s.runner(ctx, repoRoot, n.Pkg)
		if err != nil {
			out[i] = n
			continue
		}
		commits := parseGitLog(raw)
		omitted := 0
		if len(commits) > opts.MaxCommitsPerNode {
			omitted = len(commits) - opts.MaxCommitsPerNode
			commits = commits[:opts.MaxCommitsPerNode]
		}
		if len(commits) > 0 {
			n.Git = &NodeGit{Commits: commits, Omitted: omitted}
		}
		out[i] = n
	}
	return out
}

// confineToRepo rejects a pkgPath that would resolve outside repoRoot.
// Returns the resolved absolute path (unused by callers beyond validation).
func confineToRepo(repoRoot, pkgPath string) (string, error) {
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", err
	}
	absPath, err := filepath.Abs(filepath.Join(absRoot, pkgPath))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errGitPathOutsideRepo
	}
	return absPath, nil
}

// execGitLog is the default GitLogRunner: `git -C repoRoot log --follow
// --pretty=format:"%H|%P|%an|%ad|%s" --date=short -- pkgPath`, invoked via
// os/exec with an argv array (never a shell string) — pkgPath reaches git
// as one opaque argument regardless of its contents.
func execGitLog(ctx context.Context, repoRoot, pkgPath string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", repoRoot, "log", "--follow",
		"--pretty=format:%H|%P|%an|%ad|%s", "--date=short", "--", pkgPath)
	return cmd.Output()
}

// parseGitLog parses execGitLog's "%H|%P|%an|%ad|%s" lines into GitCommit
// records, preserving git log's default most-recent-first order. Uses
// SplitN(5) so a commit message containing "|" is never truncated.
func parseGitLog(raw []byte) []GitCommit {
	text := strings.TrimRight(string(raw), "\n")
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	commits := make([]GitCommit, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 5)
		if len(parts) < 5 {
			continue
		}
		var parents []string
		if parts[1] != "" {
			parents = strings.Fields(parts[1])
		}
		commits = append(commits, GitCommit{
			Hash: parts[0], Parents: parents, Author: parts[2], Date: parts[3], Message: parts[4],
		})
	}
	return commits
}
