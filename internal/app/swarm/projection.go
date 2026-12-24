// Package swarmapp holds application-layer services for swarm orchestration.
//
// Layering rule (DIP): this package imports only internal/domain/swarm and the
// standard library. It maintains read-model projections over the domain's
// SwarmEvent stream; it does not depend on any transport or infrastructure.
package swarmapp

import (
	"context"
	"sync"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// RunCompletionNotifier is notified exactly once when every worker of a swarm
// run has reached a terminal state (CD-SWARM-RUN-AGGREGATE). Consumed by
// EP-SWARM-OPENCODE-BACKEND to tear down the opencode serve process shared by
// a run's workers — this package only detects and signals completion, it
// never depends on what a subscriber does with it (DIP).
type RunCompletionNotifier interface {
	NotifyRunCompleted(ctx context.Context, runID string) error
}

// NopRunCompletionNotifier discards every notification. Used until a real
// subscriber (CD-SWARM-OPENCODE-WIRING) is wired.
type NopRunCompletionNotifier struct{}

func (NopRunCompletionNotifier) NotifyRunCompleted(_ context.Context, _ string) error { return nil }

// SwarmProjection maintains an in-memory snapshot of every worker's status,
// folding each SwarmEvent through the domain FSM (swarm.ApplySwarmEvent). A
// worker observed for the first time starts from swarm.StatusIdle. All methods
// are safe for concurrent use.
//
// The CD-109 emitter is keyed per-WorkerID and exposes no global tap, so the
// projection is fed explicitly via Apply (one event) or Consume (a subscription
// channel) rather than owning the emitter. This keeps the projection a pure,
// testable state holder; the broker wiring composes emitter → projection.
type SwarmProjection struct {
	mu        sync.Mutex
	states    map[string]swarm.SwarmWorkerStatus // workerID → status
	workerRun map[string]string                  // workerID → runID (CD-SWARM-RUN-AGGREGATE)
	sealed    map[string]bool                    // runID → orchestrator declared no more workers will join
	notified  map[string]bool                    // runID → already notified as complete
}

// NewSwarmProjection returns an empty projection ready to consume events.
func NewSwarmProjection() *SwarmProjection {
	return &SwarmProjection{
		states:    make(map[string]swarm.SwarmWorkerStatus),
		workerRun: make(map[string]string),
		sealed:    make(map[string]bool),
		notified:  make(map[string]bool),
	}
}

// Apply folds a single event into the projection. The current status of the
// event's worker (swarm.StatusIdle when first seen) is transitioned via
// swarm.ApplySwarmEvent. On a rejected transition the stored status is left
// unchanged and the FSM error is returned so callers may log it.
//
// The event's RunID is recorded ONLY when the transition actually succeeds —
// recording it unconditionally would let a rejected event (e.g. a stale
// worker ID reused by a later, unrelated run after its original worker
// already went terminal) silently reassign that worker's run membership
// without any real state change happening. A rejected event changes nothing,
// so it must not affect run grouping either.
func (p *SwarmProjection) Apply(event swarm.SwarmEvent) error {
	id := event.WorkerID.String()

	p.mu.Lock()
	defer p.mu.Unlock()

	current, ok := p.states[id]
	if !ok {
		current = swarm.StatusIdle
	}
	next, err := swarm.ApplySwarmEvent(current, event)
	if err != nil {
		return err
	}
	p.states[id] = next
	if event.RunID != "" {
		p.workerRun[id] = event.RunID
	}
	return nil
}

// MarkRunSealed declares that runID's worker roster is final — the
// orchestrator has issued its last StartWorker call for this run and no more
// workers will join it. Idempotent. Completion can only be detected (see
// TryMarkRunCompleted) for a sealed run: without this boundary, a run whose
// workers are started one at a time (the common case — see
// docs/oracle-guides/swarm.md) would appear "complete" the instant its first
// worker finishes, before later workers have even started
// (CD-SWARM-RUN-AGGREGATE review finding).
func (p *SwarmProjection) MarkRunSealed(runID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sealed[runID] = true
}

// IsRunComplete reports whether runID is sealed, has at least one known
// worker, and every worker recorded under that runID is in a terminal status.
// An unsealed run is never considered complete, regardless of worker states.
func (p *SwarmProjection) IsRunComplete(runID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.isRunCompleteLocked(runID)
}

func (p *SwarmProjection) isRunCompleteLocked(runID string) bool {
	if !p.sealed[runID] {
		return false
	}
	found := false
	for workerID, r := range p.workerRun {
		if r != runID {
			continue
		}
		found = true
		status, ok := p.states[workerID]
		if !ok || !status.IsTerminal() {
			return false
		}
	}
	return found
}

// TryMarkRunCompleted atomically checks whether runID is complete (sealed +
// all known workers terminal) AND has not already been notified, and — only
// if both hold — latches it as notified and returns true. Composing
// IsRunComplete + MarkRunNotified as two separate lock acquisitions would
// leave a window where a worker starts (or the run is sealed) between the two
// checks; this single critical section closes it. Callers should notify
// exactly when this returns true, and never otherwise.
func (p *SwarmProjection) TryMarkRunCompleted(runID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if runID == "" || p.notified[runID] || !p.isRunCompleteLocked(runID) {
		return false
	}
	p.notified[runID] = true
	return true
}

// ForgetRun releases the run-grouping bookkeeping (workerRun membership,
// sealed flag, notified latch) for runID once it has been notified complete —
// callers should call this after acting on TryMarkRunCompleted's true result,
// so a long-lived ukar-core process does not accumulate these maps forever.
// Per-worker status in Snapshot() is NOT affected — swarm.status must keep
// reporting a worker's final state after its run is forgotten.
func (p *SwarmProjection) ForgetRun(runID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for workerID, r := range p.workerRun {
		if r == runID {
			delete(p.workerRun, workerID)
		}
	}
	delete(p.sealed, runID)
	delete(p.notified, runID)
}

// MarkRunTornDown permanently marks runID as sealed+notified WITHOUT
// clearing workerRun membership — used by a manual/forced teardown
// (CD-SWARM-RUN-OBSERVABILITY) instead of ForgetRun.
//
// ForgetRun is only safe to call on a run whose completion was detected
// naturally (TryMarkRunCompleted returned true), because at that point every
// known worker is ALREADY terminal, so no future event for those workers can
// ever re-add a workerRun entry — the run's membership is finished, not just
// forgotten. A forced teardown has no such guarantee: it can target a run
// with a still-active (non-terminal) worker. If that worker later reports a
// real completion, Apply's "record RunID only on a successful transition"
// rule (see Apply's doc comment) would re-insert workerRun[worker]=runID —
// resurrecting a run whose server was already torn down, now permanently
// unsealed and unnotified, so it could never again be detected complete or
// auto-cleaned (review finding, CD-SWARM-RUN-OBSERVABILITY). MarkRunTornDown
// avoids this by leaving membership alone and instead tombstoning sealed+
// notified so: (1) the run still appears in RunSummaries with accurate,
// still-updating worker counts — it isn't hidden, just marked handled; (2)
// TryMarkRunCompleted can never fire for it again (notified is already
// true), so nothing will ever try to stop its (already-stopped) server
// again.
func (p *SwarmProjection) MarkRunTornDown(runID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sealed[runID] = true
	p.notified[runID] = true
}

// RunSummary is one runID's worker-count breakdown, for cross-session
// observability (CD-SWARM-RUN-OBSERVABILITY) — mirrors what IsRunComplete
// checks internally, but exposed per-run instead of as a single bool.
type RunSummary struct {
	RunID    string
	Workers  int
	Terminal int
	Sealed   bool
}

// RunSummaries returns a summary for every runID with at least one known
// worker (sealed or not) — a run that was never sealed still appears, with
// Sealed: false, so an operator can see it's stuck waiting for a seal rather
// than it silently not existing.
func (p *SwarmProjection) RunSummaries() []RunSummary {
	p.mu.Lock()
	defer p.mu.Unlock()

	byRun := make(map[string]*RunSummary)
	for workerID, runID := range p.workerRun {
		s, ok := byRun[runID]
		if !ok {
			s = &RunSummary{RunID: runID}
			byRun[runID] = s
		}
		s.Workers++
		if status, ok := p.states[workerID]; ok && status.IsTerminal() {
			s.Terminal++
		}
	}
	out := make([]RunSummary, 0, len(byRun))
	for runID, s := range byRun {
		s.Sealed = p.sealed[runID]
		out = append(out, *s)
	}
	return out
}

// Consume drains events from ch, applying each, until ctx is cancelled or ch is
// closed. It is the fire-and-forget goroutine path: Apply errors (rejected FSM
// transitions) are discarded here — call Apply directly to observe them.
//
// NOTE: this path does not (and cannot, on its own) detect run completion —
// that requires MarkRunSealed to have been called through some other channel
// first. Nothing in this codebase currently wires Consume for run-grouped
// events; if a future caller does, it must arrange sealing separately.
func (p *SwarmProjection) Consume(ctx context.Context, ch <-chan swarm.SwarmEvent) {
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-ch:
			if !ok {
				return
			}
			_ = p.Apply(event)
		}
	}
}

// Snapshot returns a defensive copy of the current workerID → status map.
// Mutating the result does not affect the projection.
func (p *SwarmProjection) Snapshot() map[string]swarm.SwarmWorkerStatus {
	p.mu.Lock()
	defer p.mu.Unlock()

	out := make(map[string]swarm.SwarmWorkerStatus, len(p.states))
	for id, status := range p.states {
		out[id] = status
	}
	return out
}
