package lsp

import (
	"os/exec"
	"testing"
	"time"
)

// TestKillAndReapReapsProcess reproduces CD-LSP-SESSION-KILL-NO-WAIT: a bare
// cmd.Process.Kill() without cmd.Wait() leaves a zombie under ukar-core.
// killAndReap must always end with the process reaped (ProcessState set) —
// synchronized via the returned channel, not by racing cmd.ProcessState.
func TestKillAndReapReapsProcess(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start sleep: %v", err)
	}

	select {
	case <-killAndReap(cmd):
	case <-time.After(2 * time.Second):
		t.Fatal("cmd.Wait() never returned — process left unreaped (zombie)")
	}
	if cmd.ProcessState == nil {
		t.Error("cmd.ProcessState is nil after reap — process was terminated but never collected")
	}
}
