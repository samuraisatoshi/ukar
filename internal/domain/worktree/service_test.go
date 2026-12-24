package worktree_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/worktree"
	worktreeinfra "github.com/samuraisatoshi/ukar/internal/infra/worktree"
)

// fakePort is an in-memory worktree.GitWorktreePort for unit tests that don't
// need a real git repository.
type fakePort struct {
	records         []worktree.WorktreeRecord
	deletedBranches []string
	addErr          error
}

func (f *fakePort) Add(_, path, branch string) error {
	if f.addErr != nil {
		return f.addErr
	}
	f.records = append(f.records, worktree.WorktreeRecord{CardID: filepath.Base(path), Path: path, Branch: branch})
	return nil
}

func (f *fakePort) Remove(_, path string) error {
	out := f.records[:0]
	for _, r := range f.records {
		if r.Path != path {
			out = append(out, r)
		}
	}
	f.records = out
	return nil
}

func (f *fakePort) List(_ string) ([]worktree.WorktreeRecord, error) { return f.records, nil }

func (f *fakePort) DeleteBranch(_, branch string) error {
	f.deletedBranches = append(f.deletedBranches, branch)
	return nil
}

func TestProvisionDefaultsToUkarBranch(t *testing.T) {
	port := &fakePort{}
	svc := worktree.NewWorktreeProvisioningService("/repo", "wt", port)

	res, err := svc.Provision("CD-1")
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if res.Branch != "ukar/CD-1" {
		t.Fatalf("branch = %q, want ukar/CD-1", res.Branch)
	}
	if !res.Created {
		t.Fatal("expected Created=true on first provision")
	}
}

func TestProvisionOnBranchUsesGivenBranch(t *testing.T) {
	port := &fakePort{}
	svc := worktree.NewWorktreeProvisioningService("/repo", "wt", port)

	res, err := svc.ProvisionOnBranch("w1", "feat/custom")
	if err != nil {
		t.Fatalf("ProvisionOnBranch: %v", err)
	}
	if res.Branch != "feat/custom" {
		t.Fatalf("branch = %q, want feat/custom", res.Branch)
	}
}

func TestProvisionOnBranchEmptyFallsBackToUkar(t *testing.T) {
	port := &fakePort{}
	svc := worktree.NewWorktreeProvisioningService("/repo", "wt", port)

	res, err := svc.ProvisionOnBranch("CD-2", "")
	if err != nil {
		t.Fatalf("ProvisionOnBranch: %v", err)
	}
	if res.Branch != "ukar/CD-2" {
		t.Fatalf("branch = %q, want ukar/CD-2", res.Branch)
	}
}

// AC3: a caller using Provision (cardtask.dispatch/worktree.manage's path) and
// a caller using ProvisionOnBranch (swarm's path) against the SAME service
// instance and cardID must not create a duplicate worktree — this is the
// convergence CD-1237 restores between the two call paths.
func TestProvisionThenProvisionOnBranchSameCardIsIdempotent(t *testing.T) {
	port := &fakePort{}
	svc := worktree.NewWorktreeProvisioningService("/repo", "wt", port)

	first, err := svc.Provision("CD-9")
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if !first.Created {
		t.Fatal("expected Created=true on first provision")
	}

	second, err := svc.ProvisionOnBranch("CD-9", "swarm/worker-9")
	if err != nil {
		t.Fatalf("ProvisionOnBranch: %v", err)
	}
	if second.Created {
		t.Fatal("expected Created=false — worktree for CD-9 already exists")
	}
	if second.Path != first.Path {
		t.Fatalf("path diverged: first=%q second=%q", first.Path, second.Path)
	}
	if second.Branch != first.Branch {
		t.Fatalf("idempotent hit reported branch %q, want the existing worktree's actual branch %q", second.Branch, first.Branch)
	}

	active, err := svc.ListActive()
	if err != nil {
		t.Fatalf("ListActive: %v", err)
	}
	if len(active.Records) != 1 {
		t.Fatalf("ListActive returned %d records, want 1 (no duplicate): %+v", len(active.Records), active.Records)
	}
}

// PruneAll must delete the branch for every worktree under baseDir, not just
// ukar/-prefixed ones — swarm workers provisioned via ProvisionOnBranch can
// use arbitrary branch names.
func TestPruneAllDeletesNonUkarBranches(t *testing.T) {
	port := &fakePort{}
	svc := worktree.NewWorktreeProvisioningService("/repo", "wt", port)

	if _, err := svc.Provision("CD-1"); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if _, err := svc.ProvisionOnBranch("worker-2", "swarm/worker-2"); err != nil {
		t.Fatalf("ProvisionOnBranch: %v", err)
	}

	result, err := svc.PruneAll()
	if err != nil {
		t.Fatalf("PruneAll: %v", err)
	}
	if result.Pruned != 2 {
		t.Fatalf("Pruned = %d, want 2", result.Pruned)
	}
	wantBranches := map[string]bool{"ukar/CD-1": true, "swarm/worker-2": true}
	if len(port.deletedBranches) != 2 {
		t.Fatalf("deletedBranches = %+v, want both ukar/CD-1 and swarm/worker-2", port.deletedBranches)
	}
	for _, b := range port.deletedBranches {
		if !wantBranches[b] {
			t.Fatalf("unexpected branch deleted: %q", b)
		}
	}
}

// TestRealGitAdapterConvergence provisions through the real git CLI adapter —
// the same worktreeinfra.GitAdapter used by worktree.manage, cardtask.dispatch
// and swarm — to prove convergence end-to-end against an actual repository,
// not just against a fake port.
func TestRealGitAdapterConvergence(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
	repoRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repoRoot}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(repoRoot, "README.md"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "initial")

	adapter := worktreeinfra.NewGitAdapter()
	svc := worktree.NewWorktreeProvisioningService(repoRoot, worktree.DefaultBaseDir, adapter)

	// Simulates cardtask.dispatch/worktree.manage provisioning a card...
	first, err := svc.Provision("CD-REAL-1")
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	// ...then swarm starting a worker for the same card on its own branch.
	second, err := svc.ProvisionOnBranch("CD-REAL-1", "swarm/worker-real-1")
	if err != nil {
		t.Fatalf("ProvisionOnBranch: %v", err)
	}
	if second.Created {
		t.Fatal("expected Created=false — no duplicate worktree for CD-REAL-1")
	}
	if second.Path != first.Path {
		t.Fatalf("path diverged: first=%q second=%q", first.Path, second.Path)
	}

	active, err := svc.ListActive()
	if err != nil {
		t.Fatalf("ListActive: %v", err)
	}
	if len(active.Records) != 1 {
		t.Fatalf("ListActive returned %d records, want 1 (no duplicate): %+v", len(active.Records), active.Records)
	}

	if _, err := svc.Release("CD-REAL-1"); err != nil {
		t.Fatalf("Release: %v", err)
	}
}

// TestAbsoluteBaseDirIsNotJoinedWithRepoRoot reproduces CD-WORKTREE-ABS-BASEDIR-BUG:
// WORKTREE_BASE_PATH can be configured as an absolute override (its own
// default even, in scripts/start-ukar.sh) — when baseDir is absolute, joining
// it with repoRoot would wrongly concatenate the two into a corrupted path
// (literal directories like ".../back-end/Users/alice/..." inside the target
// repo). baseAbs() must use an absolute baseDir as-is, and every operation
// (Provision/Release/PruneAll/ListActive) must agree on that resolved path.
func TestAbsoluteBaseDirIsNotJoinedWithRepoRoot(t *testing.T) {
	port := &fakePort{}
	repoRoot := "/Users/alice/Documents/DevLabs/mixed/acme-api/web/back-end"
	absBaseDir := "/Users/alice/Documents/DevLabs/typescript/ukar/.claude/worktrees"
	svc := worktree.NewWorktreeProvisioningService(repoRoot, absBaseDir, port)

	res, err := svc.Provision("CD-2274")
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	want := filepath.Join(absBaseDir, "CD-2274")
	if res.Path != want {
		t.Fatalf("Path = %q, want %q (must not duplicate repoRoot prefix)", res.Path, want)
	}
	if strings.Contains(res.Path, repoRoot) {
		t.Fatalf("Path = %q must not contain repoRoot %q at all — that's the bug", res.Path, repoRoot)
	}

	active, err := svc.ListActive()
	if err != nil {
		t.Fatalf("ListActive: %v", err)
	}
	if len(active.Records) != 1 || active.Records[0].Path != want {
		t.Fatalf("ListActive = %+v, want a single record at %q", active.Records, want)
	}

	if _, err := svc.Release("CD-2274"); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if len(port.records) != 0 {
		t.Fatalf("records after Release = %+v, want empty", port.records)
	}

	if _, err := svc.Provision("CD-2275"); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	prune, err := svc.PruneAll()
	if err != nil {
		t.Fatalf("PruneAll: %v", err)
	}
	if prune.Pruned != 1 {
		t.Fatalf("Pruned = %d, want 1", prune.Pruned)
	}
}

// ---------------------------------------------------------------------------
// SafeBaseDir (CD-WORKTREE-BASEDIR-CROSS-WORKSPACE-LEAK)
// ---------------------------------------------------------------------------

func TestSafeBaseDir_RelativeBaseDir_AlwaysPassedThrough(t *testing.T) {
	got := worktree.SafeBaseDir("/repo/foreign", "/repo/default", ".ukar/worktrees")
	if got != ".ukar/worktrees" {
		t.Errorf("got %q, want unchanged relative baseDir", got)
	}
}

func TestSafeBaseDir_AbsoluteBaseDir_SameRepo_Preserved(t *testing.T) {
	got := worktree.SafeBaseDir("/repo/default", "/repo/default", "/abs/worktrees")
	if got != "/abs/worktrees" {
		t.Errorf("got %q, want absolute override preserved for same repo", got)
	}
}

func TestSafeBaseDir_AbsoluteBaseDir_ForeignRepo_ForcedRelative(t *testing.T) {
	got := worktree.SafeBaseDir("/repo/foreign", "/repo/default", "/abs/worktrees")
	if got != worktree.DefaultBaseDir {
		t.Errorf("got %q, want DefaultBaseDir (%q) for a foreign repoRoot", got, worktree.DefaultBaseDir)
	}
}

func TestSafeBaseDir_TrailingSlashAndDotSegments_TreatedAsEqual(t *testing.T) {
	// filepath.Clean normalizes "/repo/default/" and "/repo/default/sub/.."
	// to the same "/repo/default" — same repo, absolute override preserved.
	got := worktree.SafeBaseDir("/repo/default/sub/..", "/repo/default/", "/abs/worktrees")
	if got != "/abs/worktrees" {
		t.Errorf("got %q, want absolute override preserved after Clean-equivalent paths", got)
	}
}

func TestSafeBaseDir_PathWithSpaces_ComparedLiterally(t *testing.T) {
	got := worktree.SafeBaseDir("/repo/my project", "/repo/my project", "/abs/worktrees")
	if got != "/abs/worktrees" {
		t.Errorf("got %q, want absolute override preserved for identical paths containing spaces", got)
	}
	got2 := worktree.SafeBaseDir("/repo/my project", "/repo/other project", "/abs/worktrees")
	if got2 != worktree.DefaultBaseDir {
		t.Errorf("got %q, want DefaultBaseDir for genuinely different paths with spaces", got2)
	}
}
