package swarmapp

import (
	"context"
	"fmt"
	"sync"

	"github.com/samuraisatoshi/ukar/internal/app/envregistry"
	"github.com/samuraisatoshi/ukar/internal/domain/provision"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// Selector picks the provisioner backing a worker's environment (git worktree).
type Selector interface {
	Pick() provision.Provisioner
}

// SelectorProvisioner allocates one isolated environment per worker through the
// selected mechanism and reclaims it on completion. It satisfies
// WorkerProvisioner so SwarmService depends only on the abstraction; the
// selected provisioner is remembered so Release tears down through the same
// mechanism. Safe for
// concurrent use: the workerID→env map is guarded by mu.
type SelectorProvisioner struct {
	selector    Selector
	mu          sync.Mutex
	active      map[string]workerEnv
	recorder    envregistry.Recorder
	workspaceID string
}

// workerEnv remembers which provisioner produced a worker's handle so Release
// routes to the right mechanism.
type workerEnv struct {
	prov   provision.Provisioner
	handle provision.Handle
}

// NewSelectorProvisioner returns a provisioner that allocates worker
// environments through selector.
func NewSelectorProvisioner(selector Selector) *SelectorProvisioner {
	return &SelectorProvisioner{selector: selector, active: make(map[string]workerEnv)}
}

// SetRecorder wires the durable environment registry (CD-1259, EP-121 W7) so each
// worker environment survives an ukar-core restart as a discoverable row. workspaceID
// attributes swarm environments to their workspace. A nil recorder disables
// write-through, leaving provisioning behavior unchanged.
func (p *SelectorProvisioner) SetRecorder(rec envregistry.Recorder, workspaceID string) {
	p.recorder = rec
	p.workspaceID = workspaceID
}

// Provision allocates an environment for workerID on branch and returns its
// host path. Provisioning a workerID that already
// holds an active environment is an error and leaves the existing allocation
// untouched. workerID and branch must be non-empty.
func (p *SelectorProvisioner) Provision(_ context.Context, workerID, branch string) (string, error) {
	if workerID == "" || branch == "" {
		return "", fmt.Errorf("provision: workerID and branch are required")
	}
	p.mu.Lock()
	if existing, ok := p.active[workerID]; ok {
		p.mu.Unlock()
		return "", fmt.Errorf("%w: worker %q already has an active environment %q", swarm.ErrWorkerAlreadyExists, workerID, existing.handle.ID)
	}
	prov := p.selector.Pick()
	h, err := prov.Provision(workerID, branch, workerID)
	if err != nil {
		p.mu.Unlock()
		return "", fmt.Errorf("provision: worker %q: %w", workerID, err)
	}
	p.active[workerID] = workerEnv{prov: prov, handle: h}
	p.mu.Unlock()
	p.record(workerID, h) // durable registry write-through (outside the lock)
	return h.Path, nil
}

// Release tears down the environment allocated to workerID through the same
// provisioner that created it, then drops the worker. If the teardown fails the
// worker is retained so the caller may retry. Releasing an unknown workerID is
// an error.
func (p *SelectorProvisioner) Release(_ context.Context, workerID string) error {
	p.mu.Lock()
	env, ok := p.active[workerID]
	if !ok {
		p.mu.Unlock()
		return fmt.Errorf("%w: no active environment for worker %q", swarm.ErrWorkerNotFound, workerID)
	}
	if err := env.prov.Release(env.handle); err != nil {
		p.mu.Unlock()
		return fmt.Errorf("release: worker %q: %w", workerID, err)
	}
	delete(p.active, workerID)
	p.mu.Unlock()
	p.forget(workerID, env.handle) // durable registry write-through (outside the lock)
	return nil
}

// record shadows a provisioned worker environment into the durable registry. The
// env_id is the handle id (the worktree's logical
// id), falling back to workerID when the handle carries none.
func (p *SelectorProvisioner) record(workerID string, h provision.Handle) {
	if p.recorder == nil {
		return
	}
	p.recorder.Record(envregistry.EnvRecord{
		EnvID:       envIDFor(workerID, h),
		WorkspaceID: p.workspaceID,
		Kind:        envregistry.Kind(h.Kind),
		Branch:      h.Branch,
		Path:        h.Path,
		Owner:       workerID,
		OwnerKind:   "swarm",
		Purpose:     "swarm worker " + workerID,
	})
}

// forget removes a released worker environment from the durable registry, keyed the
// same way record wrote it.
func (p *SelectorProvisioner) forget(workerID string, h provision.Handle) {
	if p.recorder == nil {
		return
	}
	p.recorder.Forget(envIDFor(workerID, h))
}

// envIDFor is the durable key for a worker's handle: its id, or workerID as fallback.
func envIDFor(workerID string, h provision.Handle) string {
	if h.ID != "" {
		return h.ID
	}
	return workerID
}

// ActiveHandles returns an immutable snapshot of the current workerID→handle
// allocations, so callers can surface each worker's mechanism and environment
// id for a worktree.
func (p *SelectorProvisioner) ActiveHandles() map[string]provision.Handle {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[string]provision.Handle, len(p.active))
	for id, env := range p.active {
		out[id] = env.handle
	}
	return out
}
