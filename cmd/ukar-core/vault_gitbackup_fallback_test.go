package main

import (
	"bytes"
	"context"
	"log/slog"
	"os/exec"
	"strings"
	"testing"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

// TestResolveVaultGitBackup_NonGitPath_FallsBackWithoutPanicking
// (CD-VAULT-GITBACKUP-FATAL-FRESH-INSTALL) reproduces the real bug: a
// VAULT_BASE_PATH that is not inside a git working tree — the normal state of
// every packaged install, since the distributed package never ships a
// git-initialised vault — used to take down the whole ukar-core boot via
// os.Exit(1). resolveVaultGitBackup must instead return a working
// BackupCommitter whose only failure mode is CommitBackup itself, named and
// non-silent, never a process exit.
func TestResolveVaultGitBackup_NonGitPath_FallsBackWithoutPanicking(t *testing.T) {
	nonGitDir := t.TempDir() // deliberately never git-initialised

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))

	backup := resolveVaultGitBackup(context.Background(), nonGitDir, logger)
	if backup == nil {
		t.Fatal("resolveVaultGitBackup returned nil — callers would panic on first use")
	}

	err := backup.CommitBackup(context.Background(), "some/doc.md", "test backup")
	if err == nil {
		t.Fatal("CommitBackup on a fallback committer must fail, never silently succeed")
	}
	if !strings.Contains(err.Error(), "vault git-backup unavailable") {
		t.Errorf("error = %q, want it to name the real cause (vault git-backup unavailable)", err.Error())
	}
	if !strings.Contains(logBuf.String(), "git backup committer unavailable") {
		t.Errorf("expected a warning log naming the fallback, got: %q", logBuf.String())
	}
}

// TestResolveVaultGitBackup_GitPath_UsesRealCommitter confirms the happy path
// (vault already inside a git working tree, e.g. this dev repo) still gets
// the real committer, not the fallback.
func TestResolveVaultGitBackup_GitPath_UsesRealCommitter(t *testing.T) {
	gitDir := t.TempDir()
	runGit(t, gitDir, "init")
	runGit(t, gitDir, "-c", "user.email=test@test", "-c", "user.name=test", "commit", "--allow-empty", "-m", "init")

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))

	backup := resolveVaultGitBackup(context.Background(), gitDir, logger)
	if _, ok := backup.(unavailableGitBackup); ok {
		t.Fatal("expected the real git backup committer for a git-initialised path, got the fallback")
	}
	if strings.Contains(logBuf.String(), "git backup committer unavailable") {
		t.Errorf("unexpected fallback warning for a valid git working tree: %q", logBuf.String())
	}
}
