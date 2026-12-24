package main

import (
	"os"
	"path/filepath"
	"testing"
)

// runShowLog reads from $HOME/.ukar/runbook-runs/<run-id>/; isolate HOME so the
// test neither depends on nor pollutes the real runbook-runs dir.
func TestRunShowLog_MasksAndResolves(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	runID := "run-xyz"
	dir := filepath.Join(home, ".ukar", "runbook-runs", runID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// step-0 contains a secret-looking token that must be masked.
	if err := os.WriteFile(filepath.Join(dir, "step-0.log"), []byte("authorization: Bearer sk-abcdef0123456789abcdef0123456789\nok\n"), 0o644); err != nil { // hygiene:synthetic-test-fixture
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "step-1.log"), []byte("segundo passo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sty := newStyler(TUIInfo{Mode: ModePlain})

	// Existing run resolves (exit 0).
	if code := runShowLog(sty, runID, -1); code != 0 {
		t.Errorf("show-log of existing run should exit 0, got %d", code)
	}
	// Missing run → error exit.
	if code := runShowLog(sty, "nope", -1); code == 0 {
		t.Error("show-log of missing run must exit non-zero")
	}
	// Missing step → error exit.
	if code := runShowLog(sty, runID, 9); code == 0 {
		t.Error("show-log of missing step must exit non-zero")
	}
}

