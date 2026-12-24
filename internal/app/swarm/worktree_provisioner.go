// Package swarmapp provides application-layer services that orchestrate swarm
// workers over domain and infrastructure ports. The worktree provisioner
// allocates one isolated git worktree per worker and reclaims it on completion.
package swarmapp

import (
	"context"
	"fmt"
	"maps"
	"sync"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/worktree"
)

// WorktreeProvisioner allocates exactly one git worktree per swarm worker,
// delegating storage to the same WorktreeProvisioningService used by
// worktree.manage and cardtask.dispatch, so swarm's worktrees are visible to
// worktree.manage listActive under the same repoRoot/baseDir. It is safe for
// concurrent use: the workerID→path map is guarded by mu.
type WorktreeProvisioner struct {
	svc    *worktree.WorktreeProvisioningService
	mu     sync.Mutex
	active map[string]string // workerID → worktree path
}

// NewWorktreeProvisioner returns a provisioner that creates worktrees through
// svc. Each worker's worktree is rooted at svc's baseDir/<workerID>.
func NewWorktreeProvisioner(svc *worktree.WorktreeProvisioningService) *WorktreeProvisioner {
	return &WorktreeProvisioner{
		svc:    svc,
		active: make(map[string]string),
	}
}

// Provision allocates a worktree for workerID on the given branch and returns
// its path. Provisioning a workerID that already holds an active worktree is
// an error and leaves the existing allocation untouched. workerID and branch
// must be non-empty.
func (p *WorktreeProvisioner) Provision(_ context.Context, workerID, branch string) (string, error) {
	if workerID == "" || branch == "" {
		return "", fmt.Errorf("worktree provision: workerID and branch are required")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if existing, ok := p.active[workerID]; ok {
		return "", fmt.Errorf("%w: worker %q already has an active worktree at %q", swarm.ErrWorkerAlreadyExists, workerID, existing)
	}
	res, err := p.svc.ProvisionOnBranch(workerID, branch)
	if err != nil {
		return "", fmt.Errorf("worktree provision: create for worker %q: %w", workerID, err)
	}
	p.active[workerID] = res.Path
	return res.Path, nil
}

// Release removes the worktree allocated to workerID, then drops the worker
// from the active set. If the removal fails the worker is retained so the
// caller may retry. Releasing an unknown workerID is an error.
func (p *WorktreeProvisioner) Release(_ context.Context, workerID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	path, ok := p.active[workerID]
	if !ok {
		return fmt.Errorf("%w: no active worktree for worker %q", swarm.ErrWorkerNotFound, workerID)
	}
	if _, err := p.svc.Release(workerID); err != nil {
		return fmt.Errorf("worktree release: remove %q for worker %q: %w", path, workerID, err)
	}
	delete(p.active, workerID)
	return nil
}

// ActivePaths returns an immutable snapshot of the current workerID→path
// allocations. Mutating the returned map does not affect the provisioner.
func (p *WorktreeProvisioner) ActivePaths() map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	snapshot := make(map[string]string, len(p.active))
	maps.Copy(snapshot, p.active)
	return snapshot
}
