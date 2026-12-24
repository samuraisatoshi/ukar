package releasegovinfra

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	releasegovapp "github.com/samuraisatoshi/ukar/internal/app/releasegov"
	"github.com/samuraisatoshi/ukar/internal/domain/releasegov"
)

type stubSec struct{}

func (stubSec) CheckCommit(_ context.Context, _, _ string) (releasegovapp.SecSurfaceSummary, error) {
	return releasegovapp.SecSurfaceSummary{Clean: true, Ref: "ref:sec:test"}, nil
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, string(out))
	}
	return string(out)
}

func TestGitInspectorCatchesAddedAndRemovedSecret(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "config", "user.email", "test@example.com")
	runGit(t, dir, "config", "user.name", "Test")

	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "README.md")
	runGit(t, dir, "commit", "-m", "base")
	baseSHA := runGit(t, dir, "rev-parse", "HEAD")
	baseSHA = baseSHA[:len(baseSHA)-1]

	// Commit 1 adds a secret; commit 2 deletes it. Range diff scan must still block.
	fakeTok := "ghp_" + "1234567890abcdefghij1234"
	if err := os.WriteFile(filepath.Join(dir, "leak.txt"), []byte("tok="+fakeTok+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "leak.txt")
	runGit(t, dir, "commit", "-m", "add secret")
	runGit(t, dir, "rm", "leak.txt")
	runGit(t, dir, "commit", "-m", "remove secret")

	store := NewMemoryReceiptStore()
	svc, err := releasegovapp.NewService(releasegovapp.Deps{
		Inspector:  NewGitInspector(func(_ context.Context, _ string) (string, error) { return dir, nil }),
		Parser:     YAMLPolicyParser{},
		SecSurface: stubSec{},
		Receipts:   store,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Preflight(context.Background(), releasegovapp.PreflightRequest{
		WorkspaceID: "demo",
		BaseRef:     baseSHA,
		HeadRef:     "HEAD",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != releasegov.VerdictBlocked || res.CommitCount != 2 {
		t.Fatalf("want BLOCKED over 2 commits, got %+v", res)
	}
}
