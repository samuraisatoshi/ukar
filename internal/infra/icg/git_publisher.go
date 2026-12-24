// Package icginfra publishes ICG snapshots (internal/domain/icg.Snapshot,
// produced by icgapp.SnapshotService.Export) to disk and git — the
// infra-layer half of CD-ICG-SNAPSHOT-EXPORT-RESTORE. Kept separate from
// icgapp/SnapshotService on purpose: Export is pure Store reads, Publish is
// file/git I/O, and neither needs to know about the other's concerns.
package icginfra

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// preferredRemotes is tried in order — "ado" first (the convention already
// used by workspace.reset-with-backup, internal/infra/httpapi/workspace/workspace_reset.go,
// and true for this UKAR repo itself), then "origin" (git's own universal
// default). Neither is guaranteed: the first live icg.snapshot-export
// against a real workspace (acme-api) had NEITHER as its only remote — it
// has both "origin" (its real Azure DevOps remote) and "sandbox" (a
// local sandboxing tool remote, not a deploy target) — so a naive
// "fall back to the single remaining remote" rule was still ambiguous there.
// Trying "origin" explicitly before that fallback resolves this correctly.
var preferredRemotes = []string{"ado", "origin"}

// snapshotDir is the path (relative to a workspace root) snapshots are
// written under.
const snapshotDir = ".icg-snapshots"

// WorkspaceRootResolver resolves a workspace ID to its physical git repo
// root. Satisfied by postgres.WorkspaceRootResolver without an adapter —
// same pattern already used by vaulthttp.FileManagerWriteHandlers.
type WorkspaceRootResolver interface {
	RootForWorkspace(ctx context.Context, workspaceID string) (string, bool)
}

// GitPublisher writes a Snapshot to <workspace_root>/.icg-snapshots/<env>.json
// and commits+pushes it to a branch dedicated to that env
// (icg-snapshots/<env>) — never the workspace's own development branch. The
// branch is exclusively managed by this publisher; a plain (non-force) push
// is always the happy path, so a non-fast-forward failure means something
// outside this flow touched the branch, which is logged loud rather than
// silently force-resolved.
type GitPublisher struct {
	resolver WorkspaceRootResolver

	mu      sync.Mutex // guards lazy creation of per-env entries in envLocks
	envLock map[string]*sync.Mutex
}

func NewGitPublisher(resolver WorkspaceRootResolver) *GitPublisher {
	return &GitPublisher{resolver: resolver, envLock: map[string]*sync.Mutex{}}
}

// lockFor returns the mutex serializing publishes for env, creating it on
// first use. The creation itself is guarded by mu so two goroutines racing
// to publish the same brand-new env never end up with two different mutexes.
func (p *GitPublisher) lockFor(env string) *sync.Mutex {
	p.mu.Lock()
	defer p.mu.Unlock()
	l, ok := p.envLock[env]
	if !ok {
		l = &sync.Mutex{}
		p.envLock[env] = l
	}
	return l
}

// Publish serializes snap to .icg-snapshots/<env>.json, commits it, and
// pushes to the env's dedicated branch — entirely inside a throwaway git
// worktree (see worktreeDir), never in the workspace's own checked-out
// working directory. Without this, `git commit` would land on whatever
// branch the human currently has checked out, permanently polluting their
// dev branch history with snapshot commits and risking their uncommitted
// changes if a checkout were involved — a real gap an early design caught
// only informally; the worktree sidesteps it structurally instead of relying
// on discipline. If the commit succeeds but the push fails (e.g. a transient
// network error), the returned error still carries the local CommitSHA —
// nothing is lost; the next Publish call creates a new commit on top and
// retries the push.
func (p *GitPublisher) Publish(ctx context.Context, snap icg.Snapshot) (icg.PublishResult, error) {
	root, ok := p.resolver.RootForWorkspace(ctx, snap.WorkspaceID)
	if !ok {
		return icg.PublishResult{}, fmt.Errorf("icg: workspace %q (mapped to env %q) is not a registered workspace with a known root", snap.WorkspaceID, snap.Env)
	}

	lock := p.lockFor(snap.Env)
	lock.Lock()
	defer lock.Unlock()

	body, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return icg.PublishResult{}, fmt.Errorf("icg: marshal snapshot for env %q: %w", snap.Env, err)
	}

	branch := "icg-snapshots/" + snap.Env
	wt, err := os.MkdirTemp("", "icg-snapshot-worktree-*")
	if err != nil {
		return icg.PublishResult{}, fmt.Errorf("icg: create worktree dir: %w", err)
	}
	defer func() { _ = p.gitRun(ctx, root, "worktree", "remove", "--force", wt) }()

	if err := p.checkoutSnapshotBranch(ctx, root, wt, branch); err != nil {
		return icg.PublishResult{}, err
	}

	relPath := filepath.Join(snapshotDir, snap.Env+".json")
	absPath := filepath.Join(wt, relPath)
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return icg.PublishResult{}, fmt.Errorf("icg: create %s: %w", filepath.Dir(absPath), err)
	}
	if err := os.WriteFile(absPath, body, 0o644); err != nil {
		return icg.PublishResult{}, fmt.Errorf("icg: write %s: %w", absPath, err)
	}

	if err := p.gitRun(ctx, wt, "add", relPath); err != nil {
		return icg.PublishResult{}, fmt.Errorf("icg: git add %s: %w", relPath, err)
	}
	commitMsg := fmt.Sprintf("icg snapshot: %s @ %s", snap.Env, snap.GeneratedAt)
	if err := p.gitRun(ctx, wt, "commit", "-m", commitMsg); err != nil {
		return icg.PublishResult{}, fmt.Errorf("icg: git commit: %w", err)
	}
	sha, err := p.gitOutput(ctx, wt, "rev-parse", "HEAD")
	if err != nil {
		return icg.PublishResult{}, fmt.Errorf("icg: resolve commit sha after commit: %w", err)
	}
	result := icg.PublishResult{Path: relPath, Branch: branch, CommitSHA: sha}

	remote, err := p.resolveRemote(ctx, wt)
	if err != nil {
		return result, fmt.Errorf("icg: commit %s is local-only (will retry on next publish): %w", sha, err)
	}
	if err := p.gitRun(ctx, wt, "push", remote, "HEAD:refs/heads/"+branch); err != nil {
		return result, fmt.Errorf("icg: git push to %s via remote %q (commit %s is local-only, will retry on next publish): %w", branch, remote, sha, err)
	}
	return result, nil
}

// resolveRemote picks which git remote to push to: the first of
// preferredRemotes the repo has configured, else the repo's only remote.
// Two or more remotes with none of preferredRemotes among them is
// ambiguous — resolveRemote refuses to guess and returns an error naming
// what it found, rather than silently picking the wrong one.
func (p *GitPublisher) resolveRemote(ctx context.Context, dir string) (string, error) {
	for _, name := range preferredRemotes {
		if _, err := p.gitOutput(ctx, dir, "remote", "get-url", name); err == nil {
			return name, nil
		}
	}
	out, err := p.gitOutput(ctx, dir, "remote")
	if err != nil {
		return "", fmt.Errorf("list remotes: %w", err)
	}
	var remotes []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			remotes = append(remotes, line)
		}
	}
	if len(remotes) == 1 {
		return remotes[0], nil
	}
	return "", fmt.Errorf("no remote named any of %v and %d remotes configured (%s) — ambiguous, refusing to guess", preferredRemotes, len(remotes), strings.Join(remotes, ", "))
}

// checkoutSnapshotBranch checks branch out into the isolated worktree wt,
// creating it off the repo's current HEAD the first time it's published. A
// plain (non -B) checkout is used for an already-existing local branch so
// its commit history — the whole point of "recuperar por versionamento" —
// is preserved across Publish calls rather than reset each time.
func (p *GitPublisher) checkoutSnapshotBranch(ctx context.Context, root, wt, branch string) error {
	if err := p.gitRun(ctx, root, "worktree", "add", "--detach", wt); err != nil {
		return fmt.Errorf("icg: create isolated worktree: %w", err)
	}
	if err := p.gitRun(ctx, wt, "checkout", branch); err == nil {
		return nil // branch already existed locally — history preserved.
	}
	if err := p.gitRun(ctx, wt, "checkout", "-b", branch); err != nil {
		return fmt.Errorf("icg: create branch %s: %w", branch, err)
	}
	return nil
}

// Fetch reads back the most recent snapshot committed for env from its
// dedicated branch — `git show branch:path` reads a blob straight out of the
// object database, so unlike Publish this never needs a worktree at all: no
// checkout of any kind touches the workspace's repo.
func (p *GitPublisher) Fetch(ctx context.Context, workspaceID, env string) (icg.Snapshot, error) {
	root, ok := p.resolver.RootForWorkspace(ctx, workspaceID)
	if !ok {
		return icg.Snapshot{}, fmt.Errorf("icg: workspace %q (mapped to env %q) is not a registered workspace with a known root", workspaceID, env)
	}
	branch := "icg-snapshots/" + env
	relPath := filepath.Join(snapshotDir, env+".json")

	// #nosec G204 — root from WorkspaceRootResolver, branch/relPath built from
	// env (an UKAR-internal identifier), never raw user input.
	cmd := exec.CommandContext(ctx, "git", "-C", root, "show", branch+":"+relPath)
	body, err := cmd.Output()
	if err != nil {
		return icg.Snapshot{}, fmt.Errorf("icg: no snapshot found for env %q on branch %q (has icg.snapshot-export ever run for it?): %w", env, branch, err)
	}
	var snap icg.Snapshot
	if err := json.Unmarshal(body, &snap); err != nil {
		return icg.Snapshot{}, fmt.Errorf("icg: parse snapshot for env %q: %w", env, err)
	}
	return snap, nil
}

func (p *GitPublisher) gitRun(ctx context.Context, root string, args ...string) error {
	// #nosec G204 — root always comes from WorkspaceRootResolver (a registered
	// workspace's own directory), args are fixed git subcommands or values this
	// package generates itself (env name, commit message), never raw user input.
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w", string(out), err)
	}
	return nil
}

func (p *GitPublisher) gitOutput(ctx context.Context, root string, args ...string) (string, error) {
	// #nosec G204 — see gitRun.
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	sha := string(out)
	for len(sha) > 0 && (sha[len(sha)-1] == '\n' || sha[len(sha)-1] == '\r') {
		sha = sha[:len(sha)-1]
	}
	return sha, nil
}
