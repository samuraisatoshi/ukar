package swarmapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// WorkerWatcher: one goroutine per worker session; it ends the worker through the
// finalizer at the session end or the time limit, and stops with the service context.
type WorkerWatcher struct {
	base      context.Context
	sessions  WorkerSessions
	finalizer *WorkerFinalizer
	registry  *WorkerRegistry
	timeout   time.Duration
	wg        sync.WaitGroup
}

// NewWorkerWatcher wires the watcher. base is the service context; timeout is
// the time limit of a worker (UKAR_SWARM_WORKER_TIMEOUT at the composition root).
func NewWorkerWatcher(base context.Context, sessions WorkerSessions, fin *WorkerFinalizer, reg *WorkerRegistry, timeout time.Duration) *WorkerWatcher {
	return &WorkerWatcher{base: base, sessions: sessions, finalizer: fin, registry: reg, timeout: timeout}
}

// Watch starts the goroutine of one worker. It does nothing when the worker
// already ends (an external end won the race with the start).
func (w *WorkerWatcher) Watch(runID, workerID, sessionID string, promptMs int64) {
	ctx, cancel := context.WithCancel(w.base)
	done := make(chan struct{})
	if !w.registry.AttachWatch(workerID, cancel, done) {
		cancel()
		return
	}
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		defer close(done)
		w.run(ctx, runID, workerID, sessionID, promptMs)
	}()
}

func (w *WorkerWatcher) run(ctx context.Context, runID, workerID, sessionID string, promptMs int64) {
	awaitCtx, cancel := context.WithTimeout(ctx, w.timeout)
	res, err := w.sessions.Await(awaitCtx, runID, sessionID, promptMs)
	timedOut := errors.Is(awaitCtx.Err(), context.DeadlineExceeded)
	cancel()
	if ctx.Err() != nil {
		return // the finalizer cancelled us, or the service stops
	}
	var end WorkerEnd
	switch {
	case err == nil:
		end = endOf(res, sessionID)
	case timedOut:
		end = WorkerEnd{Fail: true, Reason: fmt.Sprintf("timeout: the worker ran longer than %s (session %s)", w.timeout, sessionID)}
	default:
		end = WorkerEnd{Fail: true, Reason: fmt.Sprintf("await of session %s failed: %v", sessionID, err)}
	}
	end.FromWatcher = true
	if _, err := w.finalizer.End(ctx, runID, workerID, end); err != nil && !errors.Is(err, ErrWorkerBusy) {
		slog.Error("swarm: end of the watched worker failed", "run", runID, "worker", workerID, "session", sessionID, "err", err)
	}
}

// endOf maps a session outcome to the worker end.
func endOf(res SessionEnd, sessionID string) WorkerEnd {
	switch res.Outcome {
	case OutcomeSucceeded:
		return WorkerEnd{SessionEnded: true}
	case OutcomeFailed:
		return WorkerEnd{Fail: true, SessionEnded: true, Reason: fmt.Sprintf("%s: %s (session %s, outcome failed)", res.ErrType, res.ErrMessage, sessionID)}
	case OutcomeInterrupted:
		return WorkerEnd{Fail: true, SessionEnded: true, Reason: fmt.Sprintf("interrupted (session %s, outcome interrupted)", sessionID)}
	default:
		return WorkerEnd{Fail: true, SessionEnded: true, Reason: fmt.Sprintf("unknown session outcome %q (session %s)", res.Outcome, sessionID)}
	}
}

// Wait blocks until every watcher goroutine has returned.
func (w *WorkerWatcher) Wait() { w.wg.Wait() }
