package pty_test

import (
	"context"
	"strings"
	"testing"
	"time"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
	infrapty "github.com/samuraisatoshi/ukar/internal/infra/pty"
)

func TestSessionStartReturnUUID(t *testing.T) {
	mgr := infrapty.NewInMemorySessionManager()
	id, err := mgr.Start(context.Background(), "ws-1", "sh", "", "", 0)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if len(id) != 36 { // UUID length
		t.Errorf("expected UUID (36 chars), got %q (len=%d)", id, len(id))
	}
	_ = mgr.Close(context.Background(), id)
}

func TestSessionWriteRead(t *testing.T) {
	mgr := infrapty.NewInMemorySessionManager()
	id, err := mgr.Start(context.Background(), "ws-1", "sh", "", "", 0)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer mgr.Close(context.Background(), id)

	if err := mgr.Write(context.Background(), id, "echo hello\n"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	time.Sleep(100 * time.Millisecond) // let PTY process the command
	out, err := mgr.Read(context.Background(), id)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !strings.Contains(out, "hello") {
		t.Errorf("expected 'hello' in output, got %q", out)
	}
}

func TestSessionCloseIdempotent(t *testing.T) {
	mgr := infrapty.NewInMemorySessionManager()
	id, err := mgr.Start(context.Background(), "ws-1", "sh", "", "", 0)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := mgr.Close(context.Background(), id); err != nil {
		t.Fatalf("Close #1: %v", err)
	}
	// second close returns ErrSessionNotFound — that's acceptable (idempotent)
	err2 := mgr.Close(context.Background(), id)
	if err2 != nil && err2 != domainpty.ErrSessionNotFound {
		t.Errorf("Close #2 unexpected error: %v", err2)
	}
}

func TestSessionCommandNotAllowlisted(t *testing.T) {
	mgr := infrapty.NewInMemorySessionManager()
	_, err := mgr.Start(context.Background(), "ws-1", "curl", "", "", 0)
	if err == nil {
		t.Fatal("expected error for non-allowlisted command, got nil")
	}
}

func TestSessionNotFound(t *testing.T) {
	mgr := infrapty.NewInMemorySessionManager()
	_, err := mgr.Read(context.Background(), "nonexistent-id")
	if err != domainpty.ErrSessionNotFound {
		t.Errorf("want ErrSessionNotFound, got %v", err)
	}
}
