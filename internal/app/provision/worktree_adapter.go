// Package provisionapp adapts the concrete isolation mechanisms (git worktree,
// git worktrees) to the domain provision.Provisioner port.
// them at runtime (EP-121 W4).
package provisionapp

import (
	"os/exec"

	"github.com/samuraisatoshi/ukar/internal/domain/provision"
	"github.com/samuraisatoshi/ukar/internal/domain/worktree"
)

// WorktreeAdapter adapts worktree.WorktreeProvisioningService to
// provision.Provisioner. It provisions a git worktree (checkout isolation) and
// runs commands on the host in the worktree path — the mechanism the current
// dispatch/swarm flow already uses. Always healthy: git worktrees need no
// external runtime.
type WorktreeAdapter struct {
	svc *worktree.WorktreeProvisioningService
}

// NewWorktreeAdapter wraps svc as a Provisioner.
func NewWorktreeAdapter(svc *worktree.WorktreeProvisioningService) *WorktreeAdapter {
	return &WorktreeAdapter{svc: svc}
}

// Kind reports KindWorktree.
func (a *WorktreeAdapter) Kind() provision.Kind { return provision.KindWorktree }

// Healthy is always true: git worktree provisioning has no external dependency.
func (a *WorktreeAdapter) Healthy() bool { return a.svc != nil }

// Provision creates a worktree for id. An empty branch uses the service's
// default (ukar/<id>); a non-empty branch is honored (e.g. swarm workers).
func (a *WorktreeAdapter) Provision(id, branch, _ string) (provision.Handle, error) {
	var (
		res worktree.ManageResult
		err error
	)
	if branch == "" {
		res, err = a.svc.Provision(id)
	} else {
		res, err = a.svc.ProvisionOnBranch(id, branch)
	}
	if err != nil {
		return provision.Handle{}, err
	}
	return provision.Handle{
		Kind:   provision.KindWorktree,
		ID:     id,
		Branch: res.Branch,
		Path:   res.Path,
	}, nil
}

// RunCmd runs command on the host inside the worktree path via `sh -c`, the
// same execution model callers use today against the worktree checkout.
func (a *WorktreeAdapter) RunCmd(h provision.Handle, command string) (string, error) {
	cmd := exec.Command("sh", "-c", command)
	cmd.Dir = h.Path
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Release removes the worktree allocated for h.ID. Idempotent.
func (a *WorktreeAdapter) Release(h provision.Handle) error {
	_, err := a.svc.Release(h.ID)
	return err
}
