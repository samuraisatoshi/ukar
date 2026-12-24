package icginfra

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// stubResolver maps a fixed set of workspace IDs to directories, for tests.
type stubResolver map[string]string

func (r stubResolver) RootForWorkspace(_ context.Context, workspaceID string) (string, bool) {
	root, ok := r[workspaceID]
	return root, ok
}

// gitRunT runs a git command against dir and fails the test on error — test
// setup helper, not part of the code under test.
func gitRunT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// newTestWorkspaceRepo creates a real git repo with an initial commit and a
// bare "ado" remote to push to — Publish shells out to real git, so its test
// needs a real repo, not a mock.
func newTestWorkspaceRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	remote := t.TempDir()

	gitRunT(t, remote, "init", "--bare", "-q")

	gitRunT(t, root, "init", "-q", "-b", "main")
	gitRunT(t, root, "config", "user.email", "test@example.com")
	gitRunT(t, root, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("seed\n"), 0o644); err != nil {
		t.Fatalf("write seed file: %v", err)
	}
	gitRunT(t, root, "add", "README.md")
	gitRunT(t, root, "commit", "-q", "-m", "seed")
	gitRunT(t, root, "remote", "add", "ado", remote)

	return root
}

func TestGitPublisher_Publish_WritesCommitsAndPushes(t *testing.T) {
	root := newTestWorkspaceRepo(t)
	pub := NewGitPublisher(stubResolver{"W1": root})
	ctx := context.Background()

	snap := icg.Snapshot{Env: "prod", WorkspaceID: "W1", GeneratedAt: "2026-08-12T00:00:00Z",
		Entities: []icg.Entity{{ID: "e1", TypeID: "bucket", Env: "prod", Name: "b1"}},
	}

	result, err := pub.Publish(ctx, snap)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if result.Branch != "icg-snapshots/prod" {
		t.Errorf("result.Branch = %q, want icg-snapshots/prod", result.Branch)
	}
	if result.CommitSHA == "" {
		t.Error("result.CommitSHA is empty")
	}

	// The snapshot file lives only on the dedicated branch — never in the
	// main worktree's working directory (that's the point: no pollution of
	// whatever the workspace has actually checked out).
	if _, err := os.Stat(filepath.Join(root, ".icg-snapshots", "prod.json")); !os.IsNotExist(err) {
		t.Errorf("stat main worktree .icg-snapshots/prod.json = %v, want a not-exist error", err)
	}
	body := gitRunT(t, root, "show", result.Branch+":"+result.Path)
	if !strings.Contains(body, `"env": "prod"`) {
		t.Errorf("committed snapshot content = %q, want it to contain the env field", body)
	}

	// The push must have landed on the dedicated branch — never on main.
	out := gitRunT(t, root, "branch", "-a")
	if !strings.Contains(out, "icg-snapshots/prod") {
		t.Errorf("local branches = %q, want it to mention icg-snapshots/prod", out)
	}
	headBranch := gitRunT(t, root, "rev-parse", "--abbrev-ref", "HEAD")
	if headBranch != "main\n" {
		t.Errorf("HEAD branch in the main worktree after Publish = %q, want main — Publish must never touch the workspace's own checked-out branch, only an isolated worktree", headBranch)
	}
	status := gitRunT(t, root, "status", "--porcelain")
	if status != "" {
		t.Errorf("main worktree status after Publish = %q, want clean (no leftover changes)", status)
	}

	// Publishing again for the same env must append to the branch's history,
	// not reset it — the whole point of "recuperar por versionamento".
	snap.GeneratedAt = "2026-08-12T01:00:00Z"
	second, err := pub.Publish(ctx, snap)
	if err != nil {
		t.Fatalf("second Publish: %v", err)
	}
	if second.CommitSHA == result.CommitSHA {
		t.Error("second Publish produced the same commit SHA as the first — no new commit was created")
	}
	log := gitRunT(t, remoteForRoot(t, root), "log", "--oneline", "icg-snapshots/prod")
	if strings.Count(log, "\n") < 2 {
		t.Errorf("remote branch history = %q, want at least 2 commits (both publishes preserved)", log)
	}
}

// remoteForRoot resolves the "ado" remote URL configured for root — used to
// inspect the pushed branch's history directly from the bare remote.
func remoteForRoot(t *testing.T, root string) string {
	t.Helper()
	return strings.TrimSpace(gitRunT(t, root, "remote", "get-url", "ado"))
}

func TestGitPublisher_Publish_FailsForUnmappedWorkspace(t *testing.T) {
	pub := NewGitPublisher(stubResolver{})
	_, err := pub.Publish(context.Background(), icg.Snapshot{Env: "prod", WorkspaceID: "ghost"})
	if err == nil {
		t.Fatal("Publish for an unmapped workspace = nil error, want an error")
	}
}

// newTestWorkspaceRepoWithRemotes is like newTestWorkspaceRepo but names its
// bare remote(s) explicitly instead of always "ado" — for exercising
// resolveRemote's fallback/ambiguity paths.
func newTestWorkspaceRepoWithRemotes(t *testing.T, remoteNames ...string) string {
	t.Helper()
	root := t.TempDir()

	gitRunT(t, root, "init", "-q", "-b", "main")
	gitRunT(t, root, "config", "user.email", "test@example.com")
	gitRunT(t, root, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("seed\n"), 0o644); err != nil {
		t.Fatalf("write seed file: %v", err)
	}
	gitRunT(t, root, "add", "README.md")
	gitRunT(t, root, "commit", "-q", "-m", "seed")

	for _, name := range remoteNames {
		remote := t.TempDir()
		gitRunT(t, remote, "init", "--bare", "-q")
		gitRunT(t, root, "remote", "add", name, remote)
	}
	return root
}

func TestGitPublisher_Publish_UsesOnlyRemoteWhenAdoAbsent(t *testing.T) {
	root := newTestWorkspaceRepoWithRemotes(t, "upstream")
	pub := NewGitPublisher(stubResolver{"W1": root})
	ctx := context.Background()

	snap := icg.Snapshot{Env: "prod", WorkspaceID: "W1", GeneratedAt: "2026-08-12T00:00:00Z"}
	result, err := pub.Publish(ctx, snap)
	if err != nil {
		t.Fatalf("Publish (real workspace with only 'upstream', neither 'ado' nor 'origin'): %v", err)
	}
	log := gitRunT(t, root, "ls-remote", "upstream", result.Branch)
	if !strings.Contains(log, result.CommitSHA) {
		t.Errorf("upstream's %s does not contain the pushed commit %s: %q", result.Branch, result.CommitSHA, log)
	}
}

// TestGitPublisher_Publish_PrefersOriginOverExtraRemotes reproduces the exact
// shape found in the first live icg.snapshot-export against a real workspace
// (acme-api): 2 remotes, "origin" (the real deploy target) plus a second,
// unrelated one (there: "sandbox", a local sandboxing tool remote).
// "ado" absent, 2 remotes present — must still resolve unambiguously to
// "origin" rather than erroring, since "origin" is itself a preferred name.
func TestGitPublisher_Publish_PrefersOriginOverExtraRemotes(t *testing.T) {
	root := newTestWorkspaceRepoWithRemotes(t, "sandbox", "origin")
	pub := NewGitPublisher(stubResolver{"W1": root})
	ctx := context.Background()

	snap := icg.Snapshot{Env: "prod", WorkspaceID: "W1", GeneratedAt: "2026-08-12T00:00:00Z"}
	result, err := pub.Publish(ctx, snap)
	if err != nil {
		t.Fatalf("Publish (real workspace shape: sandbox + origin, no ado): %v", err)
	}
	log := gitRunT(t, root, "ls-remote", "origin", result.Branch)
	if !strings.Contains(log, result.CommitSHA) {
		t.Errorf("origin's %s does not contain the pushed commit %s: %q", result.Branch, result.CommitSHA, log)
	}
}

func TestGitPublisher_Publish_AmbiguousRemotesFailClearly(t *testing.T) {
	root := newTestWorkspaceRepoWithRemotes(t, "upstream", "fork")
	pub := NewGitPublisher(stubResolver{"W1": root})
	ctx := context.Background()

	snap := icg.Snapshot{Env: "prod", WorkspaceID: "W1", GeneratedAt: "2026-08-12T00:00:00Z"}
	result, err := pub.Publish(ctx, snap)
	if err == nil {
		t.Fatal("Publish with 2 non-preferred remotes = nil error, want an ambiguity error")
	}
	if !strings.Contains(err.Error(), "upstream") || !strings.Contains(err.Error(), "fork") {
		t.Errorf("error = %v, want it to name both upstream and fork", err)
	}
	// The commit itself must still have happened locally — only the push is
	// blocked by the ambiguity, so nothing is lost.
	if result.CommitSHA == "" {
		t.Error("result.CommitSHA is empty — the local commit must survive an unresolved-remote push failure")
	}
}

func TestGitPublisher_Fetch_RoundTripsWithPublish(t *testing.T) {
	root := newTestWorkspaceRepo(t)
	pub := NewGitPublisher(stubResolver{"W1": root})
	ctx := context.Background()

	want := icg.Snapshot{
		Env: "prod", WorkspaceID: "W1", GeneratedAt: "2026-08-12T00:00:00Z",
		Entities: []icg.Entity{{ID: "e1", TypeID: "bucket", Env: "prod", Name: "b1"}},
	}
	if _, err := pub.Publish(ctx, want); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	got, err := pub.Fetch(ctx, "W1", "prod")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if got.Env != want.Env || got.WorkspaceID != want.WorkspaceID || got.GeneratedAt != want.GeneratedAt {
		t.Errorf("Fetch = %+v, want it to match what was Published", got)
	}
	if len(got.Entities) != 1 || got.Entities[0].ID != "e1" {
		t.Errorf("Fetch.Entities = %+v, want [e1]", got.Entities)
	}

	// Fetching never checks out or otherwise touches the main worktree.
	status := gitRunT(t, root, "status", "--porcelain")
	if status != "" {
		t.Errorf("main worktree status after Fetch = %q, want clean", status)
	}
}

func TestGitPublisher_Fetch_FailsWhenNeverPublished(t *testing.T) {
	root := newTestWorkspaceRepo(t)
	pub := NewGitPublisher(stubResolver{"W1": root})
	_, err := pub.Fetch(context.Background(), "W1", "prod")
	if err == nil {
		t.Fatal("Fetch for an env that was never published = nil error, want an error")
	}
}
