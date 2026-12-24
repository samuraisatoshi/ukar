package swarmapp

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/worktree"
)

// addCall records the arguments of an Add invocation.
type addCall struct {
	branch string
	path   string
}

// fakeWorktreePort is an in-memory worktree.GitWorktreePort that records calls
// and lets tests inject failures. It performs no external git operations.
type fakeWorktreePort struct {
	added     []addCall
	removed   []string
	addErr    error
	removeErr error
}

func (f *fakeWorktreePort) Add(_, path, branch string) error {
	if f.addErr != nil {
		return f.addErr
	}
	f.added = append(f.added, addCall{branch: branch, path: path})
	return nil
}

func (f *fakeWorktreePort) List(_ string) ([]worktree.WorktreeRecord, error) { return nil, nil }

func (f *fakeWorktreePort) Remove(_, path string) error {
	if f.removeErr != nil {
		return f.removeErr
	}
	f.removed = append(f.removed, path)
	return nil
}

func (f *fakeWorktreePort) DeleteBranch(_, _ string) error { return nil }

// newTestProvisioner wires a WorktreeProvisioner on top of a real
// WorktreeProvisioningService backed by port, mirroring production wiring
// (see cmd/ukar-core/register_kanban.go) so these tests exercise the same
// shared code path as worktree.manage and cardtask.dispatch.
func newTestProvisioner(port worktree.GitWorktreePort) *WorktreeProvisioner {
	svc := worktree.NewWorktreeProvisioningService("", "/tmp/wt", port)
	return NewWorktreeProvisioner(svc)
}

// AC1: Provision registers workerID→path and calls port.Add.
func TestProvisionRegistersAndCreates(t *testing.T) {
	port := &fakeWorktreePort{}
	p := newTestProvisioner(port)

	path, err := p.Provision(context.Background(), "w1", "feat/x")
	if err != nil {
		t.Fatalf("Provision: unexpected error: %v", err)
	}
	want := filepath.Join("/tmp/wt", "w1")
	if path != want {
		t.Fatalf("path = %q, want %q", path, want)
	}
	if got := p.ActivePaths()["w1"]; got != want {
		t.Fatalf("active[w1] = %q, want %q", got, want)
	}
	if len(port.added) != 1 || port.added[0].branch != "feat/x" || port.added[0].path != want {
		t.Fatalf("port.Add not called as expected: %+v", port.added)
	}
}

// AC1: Release calls Remove and clears the map.
func TestReleaseRemovesAndClears(t *testing.T) {
	port := &fakeWorktreePort{}
	p := newTestProvisioner(port)
	path, _ := p.Provision(context.Background(), "w1", "feat/x")

	if err := p.Release(context.Background(), "w1"); err != nil {
		t.Fatalf("Release: unexpected error: %v", err)
	}
	if len(port.removed) != 1 || port.removed[0] != path {
		t.Fatalf("port.Remove not called with %q: %+v", path, port.removed)
	}
	if _, ok := p.ActivePaths()["w1"]; ok {
		t.Fatal("worker w1 still active after Release")
	}
}

// AC2: Releasing an unknown workerID returns a descriptive error.
func TestReleaseUnknownWorkerErrors(t *testing.T) {
	p := newTestProvisioner(&fakeWorktreePort{})
	err := p.Release(context.Background(), "ghost")
	if err == nil {
		t.Fatal("Release of unknown worker: expected error, got nil")
	}
	if !contains(err.Error(), "ghost") || !contains(err.Error(), "no active worktree") {
		t.Fatalf("error not descriptive: %v", err)
	}
}

func TestProvisionDuplicateWorkerErrors(t *testing.T) {
	port := &fakeWorktreePort{}
	p := newTestProvisioner(port)
	if _, err := p.Provision(context.Background(), "w1", "feat/x"); err != nil {
		t.Fatalf("first Provision: %v", err)
	}
	if _, err := p.Provision(context.Background(), "w1", "feat/y"); err == nil {
		t.Fatal("duplicate Provision: expected error, got nil")
	}
	if len(port.added) != 1 {
		t.Fatalf("duplicate Provision must not re-create: %+v", port.added)
	}
}

func TestProvisionRequiresArgs(t *testing.T) {
	p := newTestProvisioner(&fakeWorktreePort{})
	if _, err := p.Provision(context.Background(), "", "feat/x"); err == nil {
		t.Fatal("empty workerID: expected error")
	}
	if _, err := p.Provision(context.Background(), "w1", ""); err == nil {
		t.Fatal("empty branch: expected error")
	}
}

func TestProvisionCreateFailureNotRegistered(t *testing.T) {
	port := &fakeWorktreePort{addErr: errors.New("boom")}
	p := newTestProvisioner(port)
	if _, err := p.Provision(context.Background(), "w1", "feat/x"); err == nil {
		t.Fatal("expected create error")
	}
	if _, ok := p.ActivePaths()["w1"]; ok {
		t.Fatal("worker registered despite Create failure")
	}
}

func TestReleaseRetainsOnRemoveError(t *testing.T) {
	port := &fakeWorktreePort{removeErr: errors.New("locked")}
	p := newTestProvisioner(port)
	p.Provision(context.Background(), "w1", "feat/x")

	if err := p.Release(context.Background(), "w1"); err == nil {
		t.Fatal("expected remove error")
	}
	if _, ok := p.ActivePaths()["w1"]; !ok {
		t.Fatal("worker dropped despite Remove failure (no retry possible)")
	}
}

func TestActivePathsSnapshotIsImmutable(t *testing.T) {
	p := newTestProvisioner(&fakeWorktreePort{})
	p.Provision(context.Background(), "w1", "feat/x")

	snap := p.ActivePaths()
	snap["w1"] = "/hacked"
	snap["w2"] = "/injected"

	again := p.ActivePaths()
	if again["w1"] == "/hacked" {
		t.Fatal("mutating snapshot altered internal state")
	}
	if _, ok := again["w2"]; ok {
		t.Fatal("injected key leaked into internal state")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
