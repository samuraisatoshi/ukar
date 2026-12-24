package swarmapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/provision"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// stubProv is a provision.Provisioner double recording the handle it released.
type stubProv struct {
	kind     provision.Kind
	released *provision.Handle
}

func (s *stubProv) Kind() provision.Kind { return s.kind }
func (s *stubProv) Healthy() bool        { return true }
func (s *stubProv) Provision(id, branch, _ string) (provision.Handle, error) {
	path := ""
	if s.kind == provision.KindWorktree {
		path = "/wt/" + id
	}
	return provision.Handle{Kind: s.kind, ID: id, Branch: branch, Path: path}, nil
}
func (s *stubProv) RunCmd(provision.Handle, string) (string, error) { return "", nil }
func (s *stubProv) Release(h provision.Handle) error                { s.released = &h; return nil }

type stubSel struct{ p provision.Provisioner }

func (s stubSel) Pick() provision.Provisioner { return s.p }

func TestSelectorProvisioner_WorktreeReturnsPath(t *testing.T) {
	sp := NewSelectorProvisioner(stubSel{p: &stubProv{kind: provision.KindWorktree}})
	path, err := sp.Provision(context.Background(), "w1", "branch-1")
	if err != nil || path != "/wt/w1" {
		t.Fatalf("worktree provision: path=%q err=%v", path, err)
	}
	if h := sp.ActiveHandles()["w1"]; h.Kind != provision.KindWorktree || h.ID != "w1" {
		t.Fatalf("active handle wrong: %+v", h)
	}
}

func TestSelectorProvisioner_ReleaseRoutesToCreator(t *testing.T) {
	prov := &stubProv{kind: provision.KindWorktree}
	sp := NewSelectorProvisioner(stubSel{p: prov})
	if _, err := sp.Provision(context.Background(), "w1", "b"); err != nil {
		t.Fatalf("provision: %v", err)
	}
	if err := sp.Release(context.Background(), "w1"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if prov.released == nil || prov.released.ID != "w1" {
		t.Fatalf("release did not route to the creating provisioner: %+v", prov.released)
	}
	if _, ok := sp.ActiveHandles()["w1"]; ok {
		t.Fatal("worker still active after release")
	}
}

func TestSelectorProvisioner_DoubleProvisionRejected(t *testing.T) {
	sp := NewSelectorProvisioner(stubSel{p: &stubProv{kind: provision.KindWorktree}})
	if _, err := sp.Provision(context.Background(), "w1", "b"); err != nil {
		t.Fatalf("first provision: %v", err)
	}
	_, err := sp.Provision(context.Background(), "w1", "b")
	if !errors.Is(err, swarm.ErrWorkerAlreadyExists) {
		t.Fatalf("double provision must be ErrWorkerAlreadyExists, got %v", err)
	}
}

func TestSelectorProvisioner_ReleaseUnknownRejected(t *testing.T) {
	sp := NewSelectorProvisioner(stubSel{p: &stubProv{kind: provision.KindWorktree}})
	if err := sp.Release(context.Background(), "ghost"); !errors.Is(err, swarm.ErrWorkerNotFound) {
		t.Fatalf("release unknown must be ErrWorkerNotFound, got %v", err)
	}
}
