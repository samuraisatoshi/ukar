package secsurfaceinfra

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	base := []string{"-C", dir, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false"}
	cmd := exec.Command("git", append(base, args...)...)
	cmd.Env = cleanGitEnv(os.Environ())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// TestGitTreeListsBlobsOnly: a symbolic link is skipped and counted, and a non-ASCII path is not quoted.
func TestGitTreeListsBlobsOnly(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	if err := os.MkdirAll(filepath.Join(dir, "configuração"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "configuração", "firebase.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/hosts", filepath.Join(dir, "link.json")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "x")
	head := gitIn(t, dir, "rev-parse", "HEAD")
	gitIn(t, dir, "update-index", "--add", "--cacheinfo", "160000,"+head+",vendor/app") // a gitlink: a submodule with no network
	gitIn(t, dir, "commit", "-q", "-m", "submodule")
	g := NewGitTreeReader(dir)
	ctx := context.Background()
	commit, err := g.ResolveCommit(ctx, "HEAD")
	if err != nil || len(commit) < 40 {
		t.Fatalf("resolve: %q %v", commit, err)
	}
	l, err := g.ListFiles(ctx, commit)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	files := l.Files
	if len(files) != 1 || files[0].Path != "configuração/firebase.json" || files[0].Size != 2 || l.Skipped != 1 {
		t.Fatalf("files %+v skipped %d", files, l.Skipped)
	}
	if len(l.Submodules) != 1 || l.Submodules[0] != "vendor/app" {
		t.Errorf("the submodule must be named: %v", l.Submodules)
	}
	b, err := g.ReadFile(ctx, files[0])
	if err != nil || string(b) != "{}" {
		t.Errorf("read: %q %v", b, err)
	}
}

// TestGitTreeIgnoresAnOuterGitDir: GIT_DIR of an outer hook must not redirect the reader.
func TestGitTreeIgnoresAnOuterGitDir(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "x")
	want := gitIn(t, dir, "rev-parse", "HEAD")
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "absent.git"))
	got, err := NewGitTreeReader(dir).ResolveCommit(context.Background(), "HEAD")
	if err != nil || got != want {
		t.Errorf("got %q %v, want %q", got, err, want)
	}
}

func TestGitTreeReadBatchAndCache(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	for name, body := range map[string]string{
		"a.txt": "alpha\n",
		"b.txt": "beta\x00binary",
		"c.txt": "alpha\n", // shares OID with a.txt
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "batch fixture")
	g := NewGitTreeReader(dir)
	ctx := context.Background()
	sha, err := g.ResolveCommit(ctx, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	l, err := g.ListFiles(ctx, sha)
	if err != nil || len(l.Files) != 3 {
		t.Fatalf("list: %+v %v", l.Files, err)
	}
	got, err := g.ReadBatch(ctx, l.Files)
	if err != nil {
		t.Fatalf("ReadBatch: %v", err)
	}
	if string(got["a.txt"]) != "alpha\n" || string(got["c.txt"]) != "alpha\n" || string(got["b.txt"]) != "beta\x00binary" {
		t.Fatalf("unexpected batch output: %+v", got)
	}
	// Second read hits cache cleanly.
	cached, err := g.ReadFile(ctx, l.Files[0])
	if err != nil || len(cached) == 0 {
		t.Fatalf("cached ReadFile failed: %v", err)
	}
}
