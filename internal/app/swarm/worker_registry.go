package swarmapp

import (
	"context"
	"fmt"
	"sync"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// workerEntry is one registered worker. ready is false until worker-started is
// emitted; ending is set once by the finalizer claim.
type workerEntry struct {
	runID       string
	sessionID   string
	ready       bool
	ending      bool
	cancelWatch context.CancelFunc
	watchDone   <-chan struct{}
}

// runState: the workers of one run; stopping is set while the server stops;
// completed means sealed and done, so the last worker to leave stops the server.
type runState struct {
	workers   map[string]*workerEntry
	stopping  chan struct{}
	completed bool
}

// endedWorker is the tombstone of a finalized worker; emitted+failed tell the
// terminal event that went out. Pruned when the run completes.
type endedWorker struct {
	runID, sessionID string
	emitted, failed  bool
}

// claimResult is what a finalizer claim found.
type claimResult int

const (
	claimUnknown claimResult = iota
	claimOK
	claimBusy
	claimEnded
)

// WorkerRegistry: workers of each run + run server state in ONE critical section;
// the only stop path. See obsidian-vault/14-Domain-Design/opencode-v2-http-contract.md.
type WorkerRegistry struct {
	mu      sync.Mutex
	runs    map[string]*runState
	ended   map[string]endedWorker
	stopper RunCompletionNotifier
}

// NewWorkerRegistry wires the registry to the component that stops a run server.
func NewWorkerRegistry(stopper RunCompletionNotifier) *WorkerRegistry {
	return &WorkerRegistry{runs: make(map[string]*runState), ended: make(map[string]endedWorker), stopper: stopper}
}

var _ RunCompletionNotifier = (*WorkerRegistry)(nil)

// Register adds workerID before any session exists. On a stopping server it
// waits for the stop, so the caller starts a new server, never the stopping one.
func (r *WorkerRegistry) Register(ctx context.Context, runID, workerID string) error {
	for {
		r.mu.Lock()
		if owner := r.runOfLocked(workerID); owner != "" {
			r.mu.Unlock()
			return fmt.Errorf("swarm: register worker %q: already registered in run %q: %w", workerID, owner, swarm.ErrWorkerAlreadyExists)
		}
		rs := r.runs[runID]
		if rs != nil && rs.stopping != nil {
			stopped := rs.stopping
			r.mu.Unlock()
			select {
			case <-stopped:
				continue
			case <-ctx.Done():
				return fmt.Errorf("swarm: register worker %q: waiting for the stop of the run %q server: %w", workerID, runID, ctx.Err())
			}
		}
		if rs == nil {
			rs = &runState{workers: make(map[string]*workerEntry)}
			r.runs[runID] = rs
		}
		rs.workers[workerID] = &workerEntry{runID: runID}
		delete(r.ended, workerID)
		r.mu.Unlock()
		return nil
	}
}

func (r *WorkerRegistry) runOfLocked(workerID string) string {
	for runID, rs := range r.runs {
		if _, ok := rs.workers[workerID]; ok {
			return runID
		}
	}
	return ""
}

func (r *WorkerRegistry) entryLocked(workerID string) *workerEntry {
	for _, rs := range r.runs {
		if e, ok := rs.workers[workerID]; ok {
			return e
		}
	}
	return nil
}

// SetSession records the session of a registered worker.
func (r *WorkerRegistry) SetSession(workerID, sessionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := r.entryLocked(workerID); e != nil {
		e.sessionID = sessionID
	}
}

// MarkReady records that worker-started was emitted; only a ready worker can
// be claimed by a finalizer.
func (r *WorkerRegistry) MarkReady(workerID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := r.entryLocked(workerID); e != nil {
		e.ready = true
	}
}

// AttachWatch stores the watcher handles. It reports false when the worker is
// gone or already ending: the caller must then not start the watcher.
func (r *WorkerRegistry) AttachWatch(workerID string, cancel context.CancelFunc, done <-chan struct{}) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.entryLocked(workerID)
	if e == nil || e.ending {
		return false
	}
	e.cancelWatch, e.watchDone = cancel, done
	return true
}

// claim marks a ready worker as ending, once. It returns a copy of the entry,
// or the tombstone when the worker already ended.
func (r *WorkerRegistry) claim(workerID string) (workerEntry, endedWorker, claimResult) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := r.entryLocked(workerID); e != nil {
		if e.ending || !e.ready {
			return workerEntry{}, endedWorker{}, claimBusy
		}
		e.ending = true
		return *e, endedWorker{}, claimOK
	}
	if t, ok := r.ended[workerID]; ok {
		if !t.emitted {
			return workerEntry{}, t, claimBusy
		}
		return workerEntry{}, t, claimEnded
	}
	return workerEntry{}, endedWorker{}, claimUnknown
}

// markEmitted records the kind of the terminal event that went out.
func (r *WorkerRegistry) markEmitted(workerID string, failed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.ended[workerID]; ok {
		t.emitted, t.failed = true, failed
		r.ended[workerID] = t
	}
}

// forgetEnded drops the tombstone, so a retry of a failed end takes the plain path.
func (r *WorkerRegistry) forgetEnded(workerID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.ended, workerID)
}

// SessionOf returns the session id of a live or ended worker.
func (r *WorkerRegistry) SessionOf(workerID string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := r.entryLocked(workerID); e != nil && e.sessionID != "" {
		return e.sessionID, true
	}
	if t, ok := r.ended[workerID]; ok && t.sessionID != "" {
		return t.sessionID, true
	}
	return "", false
}

// Unregister removes a worker. The last one stops the server when its start
// failed (sealed or not) or when the run is completed.
func (r *WorkerRegistry) Unregister(ctx context.Context, runID, workerID string, startFailed bool) error {
	r.mu.Lock()
	rs := r.runs[runID]
	if rs == nil {
		r.mu.Unlock()
		return nil
	}
	if e, ok := rs.workers[workerID]; ok {
		delete(rs.workers, workerID)
		if !startFailed {
			r.ended[workerID] = endedWorker{runID: runID, sessionID: e.sessionID}
		}
	}
	if len(rs.workers) > 0 || rs.stopping != nil || !(startFailed || rs.completed) {
		r.mu.Unlock()
		return nil
	}
	return r.stopLocked(ctx, runID, rs)
}

// NotifyRunCompleted: the run finisher saw a sealed run with every known worker
// ended, and forgets the run next, so the tombstones of the run go too.
func (r *WorkerRegistry) NotifyRunCompleted(ctx context.Context, runID string) error {
	r.mu.Lock()
	for workerID, t := range r.ended {
		if t.runID == runID {
			delete(r.ended, workerID)
		}
	}
	rs := r.runs[runID]
	if rs == nil {
		rs = &runState{workers: make(map[string]*workerEntry)}
		r.runs[runID] = rs
	}
	// A worker still registered (preparing its session) defers the stop.
	if rs.stopping != nil || len(rs.workers) > 0 {
		rs.completed = true
		r.mu.Unlock()
		return nil
	}
	return r.stopLocked(ctx, runID, rs)
}

// stopLocked runs with r.mu held and releases it. The stop itself runs outside
// the lock; a register in between waits on rs.stopping.
func (r *WorkerRegistry) stopLocked(ctx context.Context, runID string, rs *runState) error {
	stopped := make(chan struct{})
	rs.stopping = stopped
	r.mu.Unlock()
	err := r.stopper.NotifyRunCompleted(ctx, runID)
	r.mu.Lock()
	if r.runs[runID] == rs {
		delete(r.runs, runID)
	}
	close(stopped)
	r.mu.Unlock()
	if err != nil {
		return fmt.Errorf("swarm: stop the server of run %q: %w", runID, err)
	}
	return nil
}
