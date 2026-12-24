package releasegovinfra

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	releasegovapp "github.com/samuraisatoshi/ukar/internal/app/releasegov"
	"github.com/samuraisatoshi/ukar/internal/domain/releasegov"
)

const policyRelPath = ".ukar/release-policy.yaml"

// GitInspector implements releasegovapp.RepoInspector using local git commands.
type GitInspector struct {
	resolveRoot func(ctx context.Context, workspaceID string) (string, error)
}

// NewGitInspector builds a GitInspector using the supplied workspace-root resolver.
func NewGitInspector(resolveRoot func(ctx context.Context, workspaceID string) (string, error)) *GitInspector {
	return &GitInspector{resolveRoot: resolveRoot}
}

// ResolveWorkspaceRoot returns the git root directory for workspaceID.
func (g *GitInspector) ResolveWorkspaceRoot(ctx context.Context, workspaceID string) (string, error) {
	if g.resolveRoot == nil {
		return "", fmt.Errorf("releasegov: workspace root resolver is nil")
	}
	return g.resolveRoot(ctx, workspaceID)
}

// ReadPolicyFile reads .ukar/release-policy.yaml from repoRoot when present.
func (g *GitInspector) ReadPolicyFile(_ context.Context, repoRoot string) ([]byte, bool, error) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(policyRelPath)))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("releasegov: read policy file: %w", err)
	}
	return raw, true, nil
}

// Inspect gathers branch, HEAD SHA, cleanliness, tracked files, release branches, and commit diffs.
func (g *GitInspector) Inspect(ctx context.Context, repoRoot, baseRef, headRef string) (releasegovapp.GitInspection, error) {
	if headRef == "" {
		headRef = "HEAD"
	}
	if !releasegov.IsValidBranchName(headRef) {
		return releasegovapp.GitInspection{}, fmt.Errorf("releasegov: invalid head_ref %q", headRef)
	}
	if baseRef != "" && !releasegov.IsValidBranchName(baseRef) {
		return releasegovapp.GitInspection{}, fmt.Errorf("releasegov: invalid base_ref %q", baseRef)
	}

	branch, err := gitOutput(ctx, repoRoot, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return releasegovapp.GitInspection{}, fmt.Errorf("releasegov: resolve branch: %w", err)
	}
	headSHA, err := gitOutput(ctx, repoRoot, "rev-parse", "--verify", headRef+"^{commit}")
	if err != nil {
		return releasegovapp.GitInspection{}, fmt.Errorf("releasegov: resolve head commit %s: %w", headRef, err)
	}
	statusOut, err := gitOutput(ctx, repoRoot, "status", "--porcelain")
	if err != nil {
		return releasegovapp.GitInspection{}, fmt.Errorf("releasegov: git status: %w", err)
	}
	trackedOut, err := gitOutput(ctx, repoRoot, "ls-files", "-z")
	if err != nil {
		return releasegovapp.GitInspection{}, fmt.Errorf("releasegov: git ls-files: %w", err)
	}
	relOut, err := gitOutput(ctx, repoRoot, "for-each-ref", "--format=%(refname:short)", "refs/heads/release/*")
	if err != nil {
		return releasegovapp.GitInspection{}, fmt.Errorf("releasegov: list release branches: %w", err)
	}

	revArgs := []string{"rev-list", "--max-count=50"}
	if baseRef != "" {
		if _, err := gitOutput(ctx, repoRoot, "rev-parse", "--verify", baseRef+"^{commit}"); err != nil {
			return releasegovapp.GitInspection{}, fmt.Errorf("releasegov: resolve base commit %s: %w", baseRef, err)
		}
		revArgs = append(revArgs, baseRef+".."+headSHA)
	} else {
		revArgs = append(revArgs, "-n", "1", headSHA)
	}
	shaOut, err := gitOutput(ctx, repoRoot, revArgs...)
	if err != nil {
		return releasegovapp.GitInspection{}, fmt.Errorf("releasegov: list commits: %w", err)
	}

	var commits []releasegovapp.CommitDiff
	for _, sha := range splitNonEmpty(shaOut, "\n") {
		diff, err := gitOutput(ctx, repoRoot, "show", "--format=", "--unified=0", "--no-color", sha)
		if err != nil {
			return releasegovapp.GitInspection{}, fmt.Errorf("releasegov: diff commit %s: %w", sha, err)
		}
		commits = append(commits, releasegovapp.CommitDiff{SHA: sha, Diff: diff})
	}

	return releasegovapp.GitInspection{
		Branch:                branch,
		HeadSHA:               headSHA,
		CleanTree:             statusOut == "",
		TrackedPaths:          splitNonEmpty(trackedOut, "\x00"),
		ActiveReleaseBranches: splitNonEmpty(relOut, "\n"),
		Commits:               commits,
	}, nil
}

func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

func splitNonEmpty(s, sep string) []string {
	if s == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(s, sep) {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// MemoryReceiptStore is a concurrency-safe in-memory ReceiptStore.
type MemoryReceiptStore struct {
	mu   sync.RWMutex
	data map[string]releasegov.PreflightReceipt
}

// NewMemoryReceiptStore creates an empty MemoryReceiptStore.
func NewMemoryReceiptStore() *MemoryReceiptStore {
	return &MemoryReceiptStore{data: map[string]releasegov.PreflightReceipt{}}
}

func receiptKey(ws, sha, policyHash string) string {
	return ws + "|" + sha + "|" + policyHash
}

// Save stores a preflight receipt.
func (s *MemoryReceiptStore) Save(r releasegov.PreflightReceipt) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[receiptKey(r.WorkspaceID, r.HeadSHA, r.PolicyHash)] = r
}

// Get retrieves a saved receipt when present.
func (s *MemoryReceiptStore) Get(workspaceID, headSHA, policyHash string) (releasegov.PreflightReceipt, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.data[receiptKey(workspaceID, headSHA, policyHash)]
	return r, ok
}
