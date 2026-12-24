package swarminfra

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// TestKillPID_KillsARealProcess spawns a real short-lived child and proves
// KillPID actually terminates it — not a mock assertion, a real signal.
func TestKillPID_KillsARealProcess(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start sleep: %v", err)
	}
	pid := cmd.Process.Pid

	k := NewOSTeammateKiller()
	if err := k.KillPID(context.Background(), pid); err != nil {
		t.Fatalf("KillPID: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
		// process reaped — killed successfully.
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("process was not killed within 5s of KillPID")
	}
}

// TestKillPID_AlreadyDeadIsIdempotent proves a second KillPID on an already-
// terminated process is success, not an ESRCH error — the reap loop must
// never abort on a process that died between listing and killing.
func TestKillPID_AlreadyDeadIsIdempotent(t *testing.T) {
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatalf("run true: %v", err)
	}
	pid := cmd.Process.Pid // already exited and reaped by Run()

	k := NewOSTeammateKiller()
	if err := k.KillPID(context.Background(), pid); err != nil {
		t.Errorf("KillPID on an already-dead pid must be idempotent, got: %v", err)
	}
}

// TestKillTmuxSession_NoSuchServerIsIdempotent proves killing a tmux session
// that never existed is success, not an error — the reap loop's normal case
// (most fleets are already partially/fully dead by the time reap runs).
func TestKillTmuxSession_NoSuchServerIsIdempotent(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	k := NewOSTeammateKiller()
	if err := k.KillTmuxSession(context.Background(), "ukar-test-nonexistent-session-cd-swarm-teammate-reap"); err != nil {
		t.Errorf("killing a never-existed tmux session must be idempotent, got: %v", err)
	}
}
