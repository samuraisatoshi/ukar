package swarmapp

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// Clock supplies wall-clock time to the service. The composition root injects a
// real clock; tests may inject a fixed one. SwarmService never reads the system
// clock except through the default clock installed by NewSwarmService.
type Clock interface {
	// Now returns the current time.
	Now() time.Time
}

// systemClock is the default Clock backed by time.Now.
type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// WorkerProvisioner allocates and reclaims one isolated environment per worker.
// It abstracts the provisioning mechanism (git worktree) so SwarmService
// depends only on this port (EP-121 W5). Both *WorktreeProvisioner and
// *SelectorProvisioner satisfy it.
type WorkerProvisioner interface {
	// Provision allocates the worker's environment on branch and returns its
	// host path for the provisioned worktree.
	Provision(ctx context.Context, workerID, branch string) (string, error)
	// Release tears down the worker's environment. Idempotent per worker.
	Release(ctx context.Context, workerID string) error
}

// WorkspaceProvisionerResolver resolves a workspace-scoped WorkerProvisioner
// from a request's workspace_id (ADR-016). Implementations must fail closed
// rather than falling back to the daemon boot working directory.
type WorkspaceProvisionerResolver interface {
	Resolve(ctx context.Context, workspaceID string) (WorkerProvisioner, string, error)
}

// SwarmService coordinates the lifecycle of swarm workers over the worker
// provisioner (CD-113) and the swarm event emitter (CD-109). Each lifecycle
// method performs its side effect first and emits the matching event only when
// that side effect succeeds — an event never describes work that did not occur.
type SwarmService struct {
	provisioner WorkerProvisioner
	wsResolver  WorkspaceProvisionerResolver
	emitter     swarm.SwarmEmitter
	clock       Clock
	seq         atomic.Uint64
	opencode    OpenCodeServerStarter
	supervisor  BackendSupervisor
	router      *RuntimeRouter
	localSem    *LocalPoolSemaphore

	// Per-worker provisioner tracking so Release targets the exact repo that created it.
	provMu     sync.Mutex
	workerProv map[string]WorkerProvisioner

	// Session wiring (CD-SWARM-WORKER-SESSION-WIRING); all nil when not configured.
	registry  *WorkerRegistry
	sessions  WorkerSessions
	finalizer *WorkerFinalizer
	watcher     *WorkerWatcher
	onWorkerEnd func(ctx context.Context, runID, workerID, cardRef string, failed bool, reason string)
}

// WithOnWorkerEnd attaches an optional terminal-event callback invoked after worker release.
func (s *SwarmService) WithOnWorkerEnd(fn func(ctx context.Context, runID, workerID, cardRef string, failed bool, reason string)) *SwarmService {
	s.onWorkerEnd = fn
	return s
}

// NewSwarmService wires a SwarmService to its provisioner and emitter. Both are
// required; passing a nil dependency is a programming error and will surface as
// a nil-pointer panic on first use rather than being silently tolerated.
func NewSwarmService(p WorkerProvisioner, e swarm.SwarmEmitter) *SwarmService {
	return &SwarmService{provisioner: p, emitter: e, clock: systemClock{}, workerProv: make(map[string]WorkerProvisioner)}
}

// WithWorkspaceResolver enables per-request workspace GitRoot resolution (ADR-016).
func (s *SwarmService) WithWorkspaceResolver(r WorkspaceProvisionerResolver) *SwarmService {
	s.wsResolver = r
	return s
}

func (s *SwarmService) rememberProvisioner(workerID string, p WorkerProvisioner) {
	s.provMu.Lock()
	if s.workerProv == nil {
		s.workerProv = make(map[string]WorkerProvisioner)
	}
	s.workerProv[workerID] = p
	s.provMu.Unlock()
}

func (s *SwarmService) provisionerFor(workerID string) WorkerProvisioner {
	s.provMu.Lock()
	defer s.provMu.Unlock()
	if p, ok := s.workerProv[workerID]; ok && p != nil {
		return p
	}
	return s.provisioner
}

func (s *SwarmService) forgetProvisioner(workerID string) {
	s.provMu.Lock()
	delete(s.workerProv, workerID)
	s.provMu.Unlock()
}

// WithOpenCodeServerStarter enables the opencode-serve lifecycle wiring
// (EP-SWARM-OPENCODE-BACKEND): StartWorker will call o.EnsureServer before
// provisioning. Nil (the default) disables opencode-server wiring entirely —
// StartWorker behaves exactly as before this card.
func (s *SwarmService) WithOpenCodeServerStarter(o OpenCodeServerStarter) *SwarmService {
	s.opencode = o
	return s
}

// WithBackendSupervisor wires a provider-agnostic backend supervisor (CD-SWARM-08).
func (s *SwarmService) WithBackendSupervisor(sup BackendSupervisor) *SwarmService {
	s.supervisor = sup
	return s
}

// WithRuntimeRouter wires a multi-runtime router for per-worker driver dispatch (CD-SWARM-08).
func (s *SwarmService) WithRuntimeRouter(r *RuntimeRouter) *SwarmService {
	s.router = r
	return s
}

// WithLocalSemaphore guards local unified-memory workers against GPU overcommit (CD-SWARM-08).
func (s *SwarmService) WithLocalSemaphore(sem *LocalPoolSemaphore) *SwarmService {
	s.localSem = sem
	return s
}

// WithWorkerSessions enables worker = session (registry, finalizer, watcher).
// base is the service context; timeout is the time limit of one worker.
func (s *SwarmService) WithWorkerSessions(base context.Context, sessions WorkerSessions, reg *WorkerRegistry, timeout time.Duration) *SwarmService {
	s.registry, s.sessions = reg, sessions
	s.finalizer = NewWorkerFinalizer(reg, sessions, s, cleanupTimeout)
	s.watcher = NewWorkerWatcher(base, sessions, s.finalizer, reg, timeout)
	return s
}

// cleanupTimeout bounds each cleanup call (abort, delete, find, stop).
const cleanupTimeout = 30 * time.Second

// WorkerSession returns the session id of a worker, when it has one.
func (s *SwarmService) WorkerSession(workerID string) (string, bool) {
	if s.registry == nil {
		return "", false
	}
	return s.registry.SessionOf(workerID)
}

// StartWorker is StartWorkerWith with no prompt: server and worktree only, no
// session (order and failure rules in worker_start.go).
func (s *SwarmService) StartWorker(ctx context.Context, workerID, branch, runID string) error {
	return s.StartWorkerWith(ctx, workerID, branch, runID, StartOptions{})
}

// CompleteWorker releases the worktree, then emits worker-completed (none if the release
// fails). A registered worker ends through the finalizer: exactly one terminal event.
func (s *SwarmService) CompleteWorker(ctx context.Context, workerID, runID string, card swarm.CardRef) error {
	if _, err := swarm.NewWorkerID(workerID); err != nil {
		return fmt.Errorf("swarm complete: %w", err)
	}
	if runID == "" {
		return fmt.Errorf("swarm complete: runID is required")
	}
	if s.finalizer != nil {
		if handled, err := s.finalizer.End(ctx, runID, workerID, WorkerEnd{Card: card}); handled {
			return err
		}
	}
	return s.completeNow(ctx, workerID, runID, card)
}

// FailWorker releases the worktree, then emits worker-failed (none if the release
// fails). A registered worker ends through the finalizer: exactly one terminal event.
func (s *SwarmService) FailWorker(ctx context.Context, workerID, runID, reason string) error {
	if _, err := swarm.NewWorkerID(workerID); err != nil {
		return fmt.Errorf("swarm fail: %w", err)
	}
	if runID == "" {
		return fmt.Errorf("swarm fail: runID is required")
	}
	if s.finalizer != nil {
		if handled, err := s.finalizer.End(ctx, runID, workerID, WorkerEnd{Fail: true, Reason: reason}); handled {
			return err
		}
	}
	return s.failNow(ctx, workerID, runID, reason)
}

func (s *SwarmService) completeNow(ctx context.Context, workerID, runID string, card swarm.CardRef) error {
	wid, err := swarm.NewWorkerID(workerID)
	if err != nil {
		return fmt.Errorf("swarm complete: %w", err)
	}
	if err := s.provisionerFor(workerID).Release(ctx, workerID); err != nil {
		return fmt.Errorf("swarm complete: release worker %q: %w", workerID, err)
	}
	s.forgetProvisioner(workerID)
	s.releaseWorkerResources(workerID)
	err = s.emit(ctx, wid, runID, swarm.EventWorkerCompleted, func(ev *swarm.SwarmEvent) {
		ev.CardRef = card
	})
	if err == nil && s.onWorkerEnd != nil {
		s.onWorkerEnd(ctx, runID, workerID, card.String(), false, "")
	}
	return err
}

func (s *SwarmService) failNow(ctx context.Context, workerID, runID, reason string) error {
	wid, err := swarm.NewWorkerID(workerID)
	if err != nil {
		return fmt.Errorf("swarm fail: %w", err)
	}
	if err := s.provisionerFor(workerID).Release(ctx, workerID); err != nil {
		return fmt.Errorf("swarm fail: release worker %q: %w", workerID, err)
	}
	s.forgetProvisioner(workerID)
	s.releaseWorkerResources(workerID)
	err = s.emit(ctx, wid, runID, swarm.EventWorkerFailed, func(ev *swarm.SwarmEvent) {
		ev.Err = reason
	})
	if err == nil && s.onWorkerEnd != nil {
		s.onWorkerEnd(ctx, runID, workerID, "", true, reason)
	}
	return err
}

func (s *SwarmService) releaseWorkerResources(workerID string) {
	if s.localSem != nil {
		s.localSem.Release(workerID)
	}
	if s.router != nil {
		s.router.UnbindWorker(workerID)
	}
}

// emit builds a SwarmEvent with a unique ID and the current timestamp, applies
// the kind-specific decoration, and publishes it through the emitter.
func (s *SwarmService) emit(ctx context.Context, wid swarm.WorkerID, runID string, kind swarm.EventKind, decorate func(*swarm.SwarmEvent)) error {
	ev := swarm.SwarmEvent{
		ID:       s.nextID(),
		WorkerID: wid,
		RunID:    runID,
		At:       s.clock.Now().UnixMilli(),
		Kind:     kind,
	}
	decorate(&ev)
	if err := s.emitter.Emit(ctx, ev); err != nil {
		return fmt.Errorf("swarm emit %q for worker %q: %w", kind, wid, err)
	}
	return nil
}

// nextID returns a process-unique, monotonically increasing event identifier.
func (s *SwarmService) nextID() string {
	return fmt.Sprintf("evt-%d", s.seq.Add(1))
}
