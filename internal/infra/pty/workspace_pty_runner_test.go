package pty

import (
	"context"
	"testing"
	"time"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
)

func runShell(t *testing.T, command string) (*domainpty.PtySessionResult, time.Duration) {
	t.Helper()
	runner := NewWorkspacePtyRunner()
	input := &domainpty.WorkspaceBashInput{
		Mode:    domainpty.ModeShell,
		Command: &command,
	}
	start := time.Now()
	result, err := runner.Run(context.Background(), input, nil)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return result, elapsed
}

func TestWorkspacePtyRunner_HappyPath(t *testing.T) {
	result, _ := runShell(t, "echo hello")
	if result.ExitCode != 0 {
		t.Errorf("exit code: got %d, want 0", result.ExitCode)
	}
	if result.OutputSha256 == "" {
		t.Error("OutputSha256 is empty")
	}
	if result.Lines == 0 {
		t.Error("Lines: got 0, want > 0")
	}
}

func TestWorkspacePtyRunner_NonZeroExitCode(t *testing.T) {
	result, _ := runShell(t, "exit 3")
	if result.ExitCode != 3 {
		t.Errorf("exit code: got %d, want 3", result.ExitCode)
	}
	if result.DiagnosticExcerpt == nil {
		t.Error("DiagnosticExcerpt: got nil, want set on non-zero exit")
	}
}

// TestWorkspacePtyRunner_BackgroundedChildDoesNotBlockWait is the regression
// test for the zombie-process bug: cmd.Wait() must not stay gated behind the
// ptmx read loop when the invoked command backgrounds a child that keeps the
// pty slave open. Before the fix, Run() blocked until the backgrounded sleep
// exited (or the runner's own timeout fired), leaving the already-exited
// shell process unreaped (a zombie) for the whole wait. The backgrounded
// child inherits the pty slave as its stdio, so its own exit does not gate
// this test — only the immediate shell process's exit does.
func TestWorkspacePtyRunner_BackgroundedChildDoesNotBlockWait(t *testing.T) {
	_, elapsed := runShell(t, "sleep 5 &")
	if elapsed >= 2*time.Second {
		t.Errorf("Run() took %v to return; want < 2s (Wait() must not block on the backgrounded child)", elapsed)
	}
}
