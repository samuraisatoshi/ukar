package swarmapp

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// WorkerEnd is one end of a worker: Fail+Reason or Card. SessionEnded skips the
// abort; FromWatcher means the watcher itself ends it (it must not wait for itself).
type WorkerEnd struct {
	Fail         bool
	Reason       string
	Card         swarm.CardRef
	SessionEnded bool
	FromWatcher  bool
}

// terminalEmitter releases the worktree and emits the terminal event: the
// plain CompleteWorker and FailWorker bodies of SwarmService.
type terminalEmitter interface {
	completeNow(ctx context.Context, workerID, runID string, card swarm.CardRef) error
	failNow(ctx context.Context, workerID, runID, reason string) error
}

// WorkerFinalizer ends each registered worker exactly once, with the same
// cleanup on every path: session end, timeout, swarm_complete, swarm_fail.
type WorkerFinalizer struct {
	registry       *WorkerRegistry
	sessions       WorkerSessions
	terminal       terminalEmitter
	cleanupTimeout time.Duration
}

// NewWorkerFinalizer wires the finalizer. cleanupTimeout bounds each cleanup call.
func NewWorkerFinalizer(reg *WorkerRegistry, sessions WorkerSessions, terminal terminalEmitter, cleanupTimeout time.Duration) *WorkerFinalizer {
	return &WorkerFinalizer{registry: reg, sessions: sessions, terminal: terminal, cleanupTimeout: cleanupTimeout}
}

// End ends workerID once. handled=false: unknown worker, take the plain path. A repeat of
// the same end kind is a no-op success; a starting/ending worker or another kind gives ErrWorkerBusy.
func (f *WorkerFinalizer) End(ctx context.Context, runID, workerID string, end WorkerEnd) (handled bool, err error) {
	entry, tomb, res := f.registry.claim(workerID)
	switch {
	case res == claimUnknown:
		return false, nil
	case res == claimEnded && tomb.failed == end.Fail:
		return true, nil
	case res != claimOK:
		return true, fmt.Errorf("swarm: end worker %q: %w", workerID, ErrWorkerBusy)
	}
	if runID != "" && runID != entry.runID {
		slog.Warn("swarm: end worker with a run id that differs from its start", "worker", workerID, "run", runID, "startRun", entry.runID)
	}
	runID = entry.runID
	// Cleanup must not die with the request context of the caller.
	base := context.WithoutCancel(ctx)
	if entry.cancelWatch != nil {
		entry.cancelWatch()
		if !end.FromWatcher {
			<-entry.watchDone
		}
	}
	if entry.sessionID != "" {
		f.dropSession(base, runID, workerID, entry.sessionID, !end.SessionEnded)
	}
	if err := f.bounded(base, func(c context.Context) error { return f.registry.Unregister(c, runID, workerID, false) }); err != nil {
		slog.Error("swarm: stop of the run server after the worker end failed", "run", runID, "worker", workerID, "err", err)
	}
	if end.Fail {
		err = f.terminal.failNow(base, workerID, runID, end.Reason)
	} else {
		err = f.terminal.completeNow(base, workerID, runID, end.Card)
	}
	if err != nil {
		// No event went out: let a retry take the plain path.
		f.registry.forgetEnded(workerID)
		return true, err
	}
	f.registry.markEmitted(workerID, end.Fail)
	return true, nil
}

// dropSession aborts (when the run may still go on) and deletes the session.
// Both are best effort: a failure is logged with the session id.
func (f *WorkerFinalizer) dropSession(ctx context.Context, runID, workerID, sessionID string, abort bool) {
	if abort {
		if err := f.bounded(ctx, func(c context.Context) error { return f.sessions.Abort(c, runID, sessionID) }); err != nil {
			slog.Error("swarm: abort of the worker session failed", "run", runID, "worker", workerID, "session", sessionID, "err", err)
		}
	}
	if err := f.bounded(ctx, func(c context.Context) error { return f.sessions.Delete(c, runID, sessionID) }); err != nil {
		slog.Error("swarm: delete of the worker session failed", "run", runID, "worker", workerID, "session", sessionID, "err", err)
	}
}

func (f *WorkerFinalizer) bounded(ctx context.Context, call func(context.Context) error) error {
	c, cancel := context.WithTimeout(ctx, f.cleanupTimeout)
	defer cancel()
	return call(c)
}
