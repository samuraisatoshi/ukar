package swarmapp

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// BackendSupervisor starts and stops run-scoped worker backends for one runtime kind.
type BackendSupervisor interface {
	EnsureBackend(ctx context.Context, runID string, rt swarm.RuntimeKind) error
	StopBackend(ctx context.Context, runID string, rt swarm.RuntimeKind) error
}

// OpenCodeSupervisorAdapter adapts legacy OpenCodeServerStarter + RunCompletionNotifier
// ports to BackendSupervisor so OpenCode keeps working unchanged.
type OpenCodeSupervisorAdapter struct {
	starter  OpenCodeServerStarter
	notifier RunCompletionNotifier
}

// NewOpenCodeSupervisorAdapter wraps the legacy OpenCode starter and stop notifier.
func NewOpenCodeSupervisorAdapter(starter OpenCodeServerStarter, notifier RunCompletionNotifier) *OpenCodeSupervisorAdapter {
	return &OpenCodeSupervisorAdapter{starter: starter, notifier: notifier}
}

func (a *OpenCodeSupervisorAdapter) EnsureBackend(ctx context.Context, runID string, _ swarm.RuntimeKind) error {
	if a == nil || a.starter == nil {
		return nil
	}
	_, _, err := a.starter.EnsureServer(ctx, runID)
	return err
}

func (a *OpenCodeSupervisorAdapter) StopBackend(ctx context.Context, runID string, _ swarm.RuntimeKind) error {
	if a == nil || a.notifier == nil {
		return nil
	}
	return a.notifier.NotifyRunCompleted(ctx, runID)
}

// RuntimeDriver groups the supervisor and session adapter for one RuntimeKind.
type RuntimeDriver struct {
	Kind       swarm.RuntimeKind
	Supervisor BackendSupervisor
	Sessions   WorkerSessions
}

// RuntimeRouter dispatches backend lifecycle and session calls to the driver
// matching each worker's or session's RuntimeKind.
type RuntimeRouter struct {
	mu             sync.RWMutex
	defaultKind    swarm.RuntimeKind
	drivers        map[swarm.RuntimeKind]RuntimeDriver
	workerRuntime  map[string]swarm.RuntimeKind
	sessionRuntime map[string]swarm.RuntimeKind
	runRuntimes    map[string]map[swarm.RuntimeKind]struct{}
}

var (
	_ WorkerSessions        = (*RuntimeRouter)(nil)
	_ BackendSupervisor     = (*RuntimeRouter)(nil)
	_ RunCompletionNotifier = (*RuntimeRouter)(nil)
)

// NewRuntimeRouter creates a router whose fallback runtime is defaultKind.
func NewRuntimeRouter(defaultKind swarm.RuntimeKind) *RuntimeRouter {
	if !defaultKind.Valid() {
		defaultKind = swarm.RuntimeOpenCode
	}
	return &RuntimeRouter{
		defaultKind:    defaultKind,
		drivers:        make(map[swarm.RuntimeKind]RuntimeDriver),
		workerRuntime:  make(map[string]swarm.RuntimeKind),
		sessionRuntime: make(map[string]swarm.RuntimeKind),
		runRuntimes:    make(map[string]map[swarm.RuntimeKind]struct{}),
	}
}

// RegisterDriver registers or replaces the driver for d.Kind.
func (r *RuntimeRouter) RegisterDriver(d RuntimeDriver) {
	if !d.Kind.Valid() {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drivers[d.Kind] = d
}

// HasDriver reports whether a driver is registered for kind.
func (r *RuntimeRouter) HasDriver(kind swarm.RuntimeKind) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.drivers[kind]
	return ok
}

// BindWorker associates workerID and runID with kind. Returns ErrUnsupportedRuntime
// when kind is invalid or has no registered driver.
func (r *RuntimeRouter) BindWorker(runID, workerID string, kind swarm.RuntimeKind) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !kind.Valid() {
		return fmt.Errorf("%w: %q", swarm.ErrUnsupportedRuntime, kind)
	}
	if _, ok := r.drivers[kind]; !ok {
		return fmt.Errorf("%w: no driver registered for %q", swarm.ErrUnsupportedRuntime, kind)
	}
	r.workerRuntime[workerID] = kind
	if runID != "" {
		if r.runRuntimes[runID] == nil {
			r.runRuntimes[runID] = make(map[swarm.RuntimeKind]struct{})
		}
		r.runRuntimes[runID][kind] = struct{}{}
	}
	return nil
}

// UnbindWorker clears worker-to-runtime routing state after terminal cleanup.
func (r *RuntimeRouter) UnbindWorker(workerID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.workerRuntime, workerID)
}

// RuntimeOf returns the runtime bound to workerID, or the router default.
func (r *RuntimeRouter) RuntimeOf(workerID string) swarm.RuntimeKind {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if k, ok := r.workerRuntime[workerID]; ok {
		return k
	}
	return r.defaultKind
}

func (r *RuntimeRouter) driverFor(kind swarm.RuntimeKind) (RuntimeDriver, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if kind == "" {
		kind = r.defaultKind
	}
	d, ok := r.drivers[kind]
	if !ok {
		return RuntimeDriver{}, fmt.Errorf("%w: no driver registered for %q", swarm.ErrUnsupportedRuntime, kind)
	}
	return d, nil
}

func (r *RuntimeRouter) sessionDriver(sessionID string) (RuntimeDriver, error) {
	r.mu.RLock()
	kind, ok := r.sessionRuntime[sessionID]
	if !ok {
		kind = r.defaultKind
	}
	d, dok := r.drivers[kind]
	r.mu.RUnlock()
	if !dok {
		return RuntimeDriver{}, fmt.Errorf("%w: no driver registered for %q", swarm.ErrUnsupportedRuntime, kind)
	}
	return d, nil
}

// EnsureBackend ensures the backend for rt is running for runID and records it for teardown.
func (r *RuntimeRouter) EnsureBackend(ctx context.Context, runID string, rt swarm.RuntimeKind) error {
	d, err := r.driverFor(rt)
	if err != nil {
		return err
	}
	if d.Supervisor != nil {
		if err := d.Supervisor.EnsureBackend(ctx, runID, d.Kind); err != nil {
			return err
		}
	}
	r.mu.Lock()
	if r.runRuntimes[runID] == nil {
		r.runRuntimes[runID] = make(map[swarm.RuntimeKind]struct{})
	}
	r.runRuntimes[runID][d.Kind] = struct{}{}
	r.mu.Unlock()
	return nil
}

// StopBackend stops the backend for rt on runID.
func (r *RuntimeRouter) StopBackend(ctx context.Context, runID string, rt swarm.RuntimeKind) error {
	d, err := r.driverFor(rt)
	if err != nil {
		return err
	}
	if d.Supervisor == nil {
		return nil
	}
	return d.Supervisor.StopBackend(ctx, runID, d.Kind)
}

// ActiveRuntimes returns a snapshot of runID -> registered RuntimeKinds (ADR-016).
func (r *RuntimeRouter) ActiveRuntimes() map[string][]swarm.RuntimeKind {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string][]swarm.RuntimeKind, len(r.runRuntimes))
	for runID, kinds := range r.runRuntimes {
		list := make([]swarm.RuntimeKind, 0, len(kinds))
		for k := range kinds {
			list = append(list, k)
		}
		out[runID] = list
	}
	return out
}

// NotifyRunCompleted stops every backend started for runID and clears run state.
func (r *RuntimeRouter) NotifyRunCompleted(ctx context.Context, runID string) error {
	r.mu.Lock()
	kinds := make([]swarm.RuntimeKind, 0, len(r.runRuntimes[runID]))
	for k := range r.runRuntimes[runID] {
		kinds = append(kinds, k)
	}
	delete(r.runRuntimes, runID)
	r.mu.Unlock()

	var errs []error
	for _, k := range kinds {
		if err := r.StopBackend(ctx, runID, k); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (r *RuntimeRouter) Create(ctx context.Context, req OpenSessionRequest) (string, error) {
	kind := req.Runtime
	if kind == "" {
		kind = r.RuntimeOf(req.Tag.WorkerID)
	}
	d, err := r.driverFor(kind)
	if err != nil {
		return "", err
	}
	if d.Sessions == nil {
		return "", fmt.Errorf("%w: driver %q has no session adapter", swarm.ErrUnsupportedRuntime, d.Kind)
	}
	req.Runtime = d.Kind
	id, err := d.Sessions.Create(ctx, req)
	if err != nil {
		return "", err
	}
	r.mu.Lock()
	r.sessionRuntime[id] = d.Kind
	r.mu.Unlock()
	return id, nil
}

func (r *RuntimeRouter) Prompt(ctx context.Context, runID, sessionID, text string) (int64, error) {
	d, err := r.sessionDriver(sessionID)
	if err != nil {
		return 0, err
	}
	return d.Sessions.Prompt(ctx, runID, sessionID, text)
}

func (r *RuntimeRouter) Await(ctx context.Context, runID, sessionID string, promptMs int64) (SessionEnd, error) {
	d, err := r.sessionDriver(sessionID)
	if err != nil {
		return SessionEnd{}, err
	}
	return d.Sessions.Await(ctx, runID, sessionID, promptMs)
}

func (r *RuntimeRouter) Abort(ctx context.Context, runID, sessionID string) error {
	d, err := r.sessionDriver(sessionID)
	if err != nil {
		return err
	}
	return d.Sessions.Abort(ctx, runID, sessionID)
}

func (r *RuntimeRouter) Delete(ctx context.Context, runID, sessionID string) error {
	d, err := r.sessionDriver(sessionID)
	if err != nil {
		return err
	}
	err = d.Sessions.Delete(ctx, runID, sessionID)
	r.mu.Lock()
	delete(r.sessionRuntime, sessionID)
	r.mu.Unlock()
	return err
}

func (r *RuntimeRouter) Find(ctx context.Context, runID string, tag SessionTag) ([]string, error) {
	d, err := r.driverFor(r.RuntimeOf(tag.WorkerID))
	if err != nil {
		return nil, err
	}
	if d.Sessions == nil {
		return nil, nil
	}
	return d.Sessions.Find(ctx, runID, tag)
}
