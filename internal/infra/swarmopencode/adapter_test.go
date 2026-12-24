package swarmopencode

import (
	"context"
	"errors"
	"testing"
)

// fakeSupervisor stands in for *opencodeserve.Supervisor: one running server
// per runID, keyed by an incrementing port/pid pair so tests can tell servers
// apart.
type fakeSupervisor struct {
	next    int
	servers map[string]struct{ port, pid int }
}

func newFakeSupervisor() *fakeSupervisor {
	return &fakeSupervisor{servers: map[string]struct{ port, pid int }{}}
}

func (f *fakeSupervisor) EnsureServer(_ context.Context, runID string) (int, string, error) {
	if h, ok := f.servers[runID]; ok {
		return h.port, "secret-" + runID, nil
	}
	f.next++
	h := struct{ port, pid int }{port: 4096 + f.next, pid: 1000 + f.next}
	f.servers[runID] = h
	return h.port, "secret-" + runID, nil
}

func (f *fakeSupervisor) StopServer(runID string) error {
	delete(f.servers, runID)
	return nil
}

func (f *fakeSupervisor) PID(runID string) (int, bool) {
	h, ok := f.servers[runID]
	return h.pid, ok
}

// fakeRecorder records Upsert/Delete calls and can be scripted to fail either.
type fakeRecorder struct {
	upserted  []Record
	deleted   []string
	upsertErr error
	deleteErr error
}

func (f *fakeRecorder) Upsert(_ context.Context, rec Record) error {
	if f.upsertErr != nil {
		return f.upsertErr
	}
	f.upserted = append(f.upserted, rec)
	return nil
}

func (f *fakeRecorder) Delete(_ context.Context, runID string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, runID)
	return nil
}

func TestAdapter_EnsureServer_PersistsPortAndPID(t *testing.T) {
	sup := newFakeSupervisor()
	rec := &fakeRecorder{}
	a := NewAdapter(sup, rec, "UKAR")

	port, password, err := a.EnsureServer(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("EnsureServer: %v", err)
	}
	if port == 0 || password == "" {
		t.Fatalf("EnsureServer: got port=%d password=%q, want both non-zero/non-empty", port, password)
	}
	if len(rec.upserted) != 1 {
		t.Fatalf("Upsert calls = %d, want 1", len(rec.upserted))
	}
	got := rec.upserted[0]
	if got.RunID != "run-1" || got.WorkspaceID != "UKAR" || got.Port != port || got.PID == 0 {
		t.Errorf("persisted record = %+v, want RunID=run-1 WorkspaceID=UKAR Port=%d PID!=0", got, port)
	}
}

// A Recorder failure must not fail EnsureServer — the server itself started
// fine, and this table is a best-effort observability shadow, not a
// dependency of the actual opencode process.
func TestAdapter_EnsureServer_RecorderFailureDoesNotFailStart(t *testing.T) {
	sup := newFakeSupervisor()
	rec := &fakeRecorder{upsertErr: errors.New("db down")}
	a := NewAdapter(sup, rec, "UKAR")

	if _, _, err := a.EnsureServer(context.Background(), "run-1"); err != nil {
		t.Fatalf("EnsureServer: want nil despite Recorder failure, got %v", err)
	}
}

func TestAdapter_NotifyRunCompleted_StopsServerAndDeletesRecord(t *testing.T) {
	sup := newFakeSupervisor()
	rec := &fakeRecorder{}
	a := NewAdapter(sup, rec, "UKAR")

	if _, _, err := a.EnsureServer(context.Background(), "run-1"); err != nil {
		t.Fatalf("EnsureServer: %v", err)
	}
	if err := a.NotifyRunCompleted(context.Background(), "run-1"); err != nil {
		t.Fatalf("NotifyRunCompleted: %v", err)
	}
	if len(rec.deleted) != 1 || rec.deleted[0] != "run-1" {
		t.Errorf("Delete calls = %v, want exactly [run-1]", rec.deleted)
	}

	// The server must actually be gone: EnsureServer for the same runID
	// launches a fresh one rather than reusing a stale handle.
	if _, ok := sup.PID("run-1"); ok {
		t.Error("PID: want no server tracked for run-1 after NotifyRunCompleted")
	}
}

// A Recorder.Delete failure must not fail NotifyRunCompleted — the process
// was already stopped, which is the operationally important part.
func TestAdapter_NotifyRunCompleted_RecorderDeleteFailureDoesNotFail(t *testing.T) {
	sup := newFakeSupervisor()
	rec := &fakeRecorder{deleteErr: errors.New("db down")}
	a := NewAdapter(sup, rec, "UKAR")

	if _, _, err := a.EnsureServer(context.Background(), "run-1"); err != nil {
		t.Fatalf("EnsureServer: %v", err)
	}
	if err := a.NotifyRunCompleted(context.Background(), "run-1"); err != nil {
		t.Fatalf("NotifyRunCompleted: want nil despite Recorder failure, got %v", err)
	}
}
