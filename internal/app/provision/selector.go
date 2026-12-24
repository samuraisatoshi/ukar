package provisionapp

import "github.com/samuraisatoshi/ukar/internal/domain/provision"

// Selector returns the active Provisioner for isolated worker/card execution.
// Currently backed by git worktrees.
type Selector struct {
	worktree provision.Provisioner
}

// NewSelector builds a selector backed by the worktree provisioner.
func NewSelector(worktree provision.Provisioner) *Selector {
	return &Selector{worktree: worktree}
}

// Pick returns the configured worktree Provisioner.
func (s *Selector) Pick() provision.Provisioner {
	return s.worktree
}
