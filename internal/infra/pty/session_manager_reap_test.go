package pty

// CD-PTY-SESSION-MANAGER-WAIT: whitebox regression tests proving
// InMemorySessionManager reaps its child process (calls cmd.Wait()) on all 3
// termination paths — Close(), reaper()/TTL expiry, and the process exiting
// on its own. Before this fix none of the 3 paths ever called Wait(), leaving
// every session's process a zombie until ukar-core itself exited.
//
// Each test waits on the session's own waitDone channel (closed exactly when
// the background cmd.Wait() goroutine returns) with a bounded timeout, then
// asserts cmd.ProcessState is non-nil — ProcessState is only ever set by a
// successful Wait().

import (
	"context"
	"testing"
	"time"
)

func waitReaped(t *testing.T, s *activeSession, timeout time.Duration) {
	t.Helper()
	select {
	case <-s.waitDone:
	case <-time.After(timeout):
		t.Fatal("cmd.Wait() never returned — process left unreaped (zombie)")
	}
	if s.cmd.ProcessState == nil {
		t.Error("cmd.ProcessState is nil after reap — process was terminated but never collected")
	}
}

func sessionByID(t *testing.T, m *InMemorySessionManager, id string) *activeSession {
	t.Helper()
	m.mu.RLock()
	s := m.sessions[id]
	m.mu.RUnlock()
	if s == nil {
		t.Fatal("session not found in manager's session map")
	}
	return s
}

// TestSessionManager_Close_ReapsProcess: Close() kills the process; the
// decoupled Wait() goroutine launched in Start() must still reap it.
func TestSessionManager_Close_ReapsProcess(t *testing.T) {
	m := NewInMemorySessionManager()
	id, err := m.Start(context.Background(), "ws-1", "sh", "", "", 0)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	s := sessionByID(t, m, id)

	if err := m.Close(context.Background(), id); err != nil {
		t.Fatalf("Close: %v", err)
	}
	waitReaped(t, s, 2*time.Second)
}

// TestSessionManager_Reaper_ReapsProcess: a TTL-expired session is killed by
// reapExpired() (the reaper's sweep, triggered here without waiting on the
// real 5-minute ticker); the same decoupled Wait() goroutine must reap it.
func TestSessionManager_Reaper_ReapsProcess(t *testing.T) {
	m := NewInMemorySessionManager()
	id, err := m.Start(context.Background(), "ws-1", "sh", "", "", time.Nanosecond)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	s := sessionByID(t, m, id)

	time.Sleep(time.Millisecond) // guarantee the 1ns TTL has elapsed
	m.reapExpired()

	waitReaped(t, s, 2*time.Second)
}

// TestSessionManager_NaturalExit_ReapsProcess: the shell exits on its own
// (no Close()/Kill() from the manager) — a distinct path from the other two,
// since nothing calls Process.Kill() here. drain() sees EOF, but reaping the
// process is exactly what the decoupled Wait() goroutine from Start() is for.
func TestSessionManager_NaturalExit_ReapsProcess(t *testing.T) {
	m := NewInMemorySessionManager()
	id, err := m.Start(context.Background(), "ws-1", "sh", "", "", 0)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	s := sessionByID(t, m, id)

	if err := m.Write(context.Background(), id, "exit\n"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	waitReaped(t, s, 2*time.Second)
}
