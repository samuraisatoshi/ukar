package provisionapp

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/provision"
)

type stubProvisioner struct {
	kind    provision.Kind
	healthy bool
}

func (s stubProvisioner) Kind() provision.Kind { return s.kind }
func (s stubProvisioner) Healthy() bool        { return s.healthy }
func (s stubProvisioner) Provision(id, _, _ string) (provision.Handle, error) {
	return provision.Handle{Kind: s.kind, ID: id}, nil
}
func (s stubProvisioner) RunCmd(provision.Handle, string) (string, error) { return "", nil }
func (s stubProvisioner) Release(provision.Handle) error                  { return nil }

func wt() stubProvisioner { return stubProvisioner{kind: provision.KindWorktree, healthy: true} }

func TestSelector_ReturnsWorktree(t *testing.T) {
	s := NewSelector(wt())
	if got := s.Pick().Kind(); got != provision.KindWorktree {
		t.Fatalf("want worktree, got %q", got)
	}
}

func TestWorktreeAdapter_KindAndHealthy(t *testing.T) {
	a := NewWorktreeAdapter(nil)
	if a.Kind() != provision.KindWorktree {
		t.Fatalf("kind: %q", a.Kind())
	}
	if a.Healthy() {
		t.Fatal("nil svc must be unhealthy")
	}
}
