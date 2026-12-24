package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func gitInitTemp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	return dir
}

func gitCommitFile(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", name}, {"commit", "-m", "add " + name}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
}

func TestRunPreflightOffline(t *testing.T) {
	clean := gitInitTemp(t)
	gitCommitFile(t, clean, "README.md", "clean repo\n")
	if err := os.MkdirAll(filepath.Join(clean, ".ukar"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clean, ".ukar", "release-policy.yaml"), []byte("version: 1\nvisibility: public\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Policy file is untracked; commit it so clean tree passes.
	gitCommitFile(t, clean, ".ukar/release-policy.yaml", "version: 1\nvisibility: public\n")
	if code := runPreflight([]string{"--dir", clean, "--offline"}); code != 0 {
		t.Fatalf("clean repo offline preflight exited %d, want 0", code)
	}

	dirty := gitInitTemp(t)
	fakeTok := "ghp_" + "1234567890abcdefghij1234"
	gitCommitFile(t, dirty, "leak.txt", "token="+fakeTok+"\n")
	gitCommitFile(t, dirty, ".ukar/release-policy.yaml", "version: 1\nvisibility: public\n")
	// Re-check commit containing leak.
	if code := runPreflight([]string{"--dir", dirty, "--offline", "--head", "HEAD~1"}); code != 1 {
		t.Fatalf("secret repo offline preflight exited %d, want 1", code)
	}
	if code := runPreflight([]string{"--help"}); code != 0 {
		t.Fatalf("preflight --help exited %d, want 0", code)
	}
}
