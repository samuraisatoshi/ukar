package swarmapp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

func mustWorker(t *testing.T, id string) swarm.WorkerID {
	t.Helper()
	w, err := swarm.NewWorkerID(id)
	if err != nil {
		t.Fatalf("NewWorkerID(%q): %v", id, err)
	}
	return w
}

func evt(w swarm.WorkerID, kind swarm.EventKind) swarm.SwarmEvent {
	return swarm.SwarmEvent{WorkerID: w, Kind: kind}
}

func runEvt(w swarm.WorkerID, runID string, kind swarm.EventKind) swarm.SwarmEvent {
	return swarm.SwarmEvent{WorkerID: w, RunID: runID, Kind: kind}
}

// AC1: Snapshot reflects worker states after Apply of received events, driven
// through the domain FSM.
func TestSwarmProjection_SnapshotReflectsAppliedEvents(t *testing.T) {
	p := NewSwarmProjection()
	w1 := mustWorker(t, "w1")
	w2 := mustWorker(t, "w2")

	// w1: idle → active → blocked.
	for _, k := range []swarm.EventKind{swarm.EventWorkerStarted, swarm.EventWorkerBlocked} {
		if err := p.Apply(evt(w1, k)); err != nil {
			t.Fatalf("Apply(w1,%s): %v", k, err)
		}
	}
	// w2: idle → active → done (terminal).
	for _, k := range []swarm.EventKind{swarm.EventWorkerStarted, swarm.EventWorkerCompleted} {
		if err := p.Apply(evt(w2, k)); err != nil {
			t.Fatalf("Apply(w2,%s): %v", k, err)
		}
	}

	snap := p.Snapshot()
	if got := snap["w1"]; got != swarm.StatusBlocked {
		t.Errorf("w1 = %q, want %q", got, swarm.StatusBlocked)
	}
	if got := snap["w2"]; got != swarm.StatusDone {
		t.Errorf("w2 = %q, want %q", got, swarm.StatusDone)
	}
}

func TestSwarmProjection_RejectedTransitionLeavesStateUnchanged(t *testing.T) {
	p := NewSwarmProjection()
	w := mustWorker(t, "w1")

	if err := p.Apply(evt(w, swarm.EventWorkerStarted)); err != nil {
		t.Fatalf("started: %v", err)
	}
	if err := p.Apply(evt(w, swarm.EventWorkerCompleted)); err != nil {
		t.Fatalf("completed: %v", err)
	}
	// Worker is now terminal (done); any further event must be rejected.
	if err := p.Apply(evt(w, swarm.EventWorkerStarted)); err == nil {
		t.Fatal("expected FSM error applying event to terminal worker")
	}
	if got := p.Snapshot()["w1"]; got != swarm.StatusDone {
		t.Errorf("w1 = %q, want %q (unchanged after rejected transition)", got, swarm.StatusDone)
	}
}

func TestSwarmProjection_SnapshotIsDefensiveCopy(t *testing.T) {
	p := NewSwarmProjection()
	w := mustWorker(t, "w1")
	if err := p.Apply(evt(w, swarm.EventWorkerStarted)); err != nil {
		t.Fatalf("started: %v", err)
	}

	snap := p.Snapshot()
	snap["w1"] = swarm.StatusError
	snap["ghost"] = swarm.StatusActive

	fresh := p.Snapshot()
	if got := fresh["w1"]; got != swarm.StatusActive {
		t.Errorf("w1 = %q, want %q — snapshot mutation leaked", got, swarm.StatusActive)
	}
	if _, ok := fresh["ghost"]; ok {
		t.Error("ghost worker leaked into projection from mutated snapshot")
	}
}

func TestSwarmProjection_ConsumeDrainsChannelUntilClosed(t *testing.T) {
	p := NewSwarmProjection()
	w := mustWorker(t, "w1")

	ch := make(chan swarm.SwarmEvent, 2)
	ch <- evt(w, swarm.EventWorkerStarted)
	ch <- evt(w, swarm.EventWorkerIdled)
	close(ch)

	p.Consume(context.Background(), ch) // returns when ch is drained + closed

	if got := p.Snapshot()["w1"]; got != swarm.StatusIdle {
		t.Errorf("w1 = %q, want %q after consuming started+idled", got, swarm.StatusIdle)
	}
}

func TestSwarmProjection_ConsumeStopsOnContextCancel(t *testing.T) {
	p := NewSwarmProjection()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan struct{})
	go func() {
		p.Consume(ctx, make(chan swarm.SwarmEvent)) // never sends
		close(done)
	}()
	<-done // must return promptly on cancelled context
}

// AC (CD-SWARM-RUN-AGGREGATE): IsRunComplete is true once a SEALED run has
// every worker recorded under its runID in a terminal status.
func TestSwarmProjection_IsRunComplete_AllWorkersTerminal(t *testing.T) {
	p := NewSwarmProjection()
	w1, w2 := mustWorker(t, "w1"), mustWorker(t, "w2")

	for _, ev := range []swarm.SwarmEvent{
		runEvt(w1, "run-1", swarm.EventWorkerStarted),
		runEvt(w2, "run-1", swarm.EventWorkerStarted),
		runEvt(w1, "run-1", swarm.EventWorkerCompleted),
	} {
		if err := p.Apply(ev); err != nil {
			t.Fatalf("Apply(%+v): %v", ev, err)
		}
	}
	p.MarkRunSealed("run-1")
	if p.IsRunComplete("run-1") {
		t.Fatal("IsRunComplete: want false while w2 is still active")
	}

	if err := p.Apply(runEvt(w2, "run-1", swarm.EventWorkerFailed)); err != nil {
		t.Fatalf("Apply(w2 failed): %v", err)
	}
	if !p.IsRunComplete("run-1") {
		t.Fatal("IsRunComplete: want true once every worker of run-1 is terminal (done or error)")
	}
}

// A runID with no known workers is not complete — absence is not completion.
func TestSwarmProjection_IsRunComplete_UnknownRunID_False(t *testing.T) {
	p := NewSwarmProjection()
	p.MarkRunSealed("never-started")
	if p.IsRunComplete("never-started") {
		t.Fatal("IsRunComplete: want false for a runID with no recorded workers")
	}
}

// An UNSEALED run is never complete, even with every known worker terminal —
// the orchestrator may still be about to start more workers for it
// (CD-SWARM-RUN-AGGREGATE review finding: staggered worker starts).
func TestSwarmProjection_IsRunComplete_UnsealedRun_NeverComplete(t *testing.T) {
	p := NewSwarmProjection()
	w1 := mustWorker(t, "w1")

	if err := p.Apply(runEvt(w1, "run-1", swarm.EventWorkerStarted)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if err := p.Apply(runEvt(w1, "run-1", swarm.EventWorkerCompleted)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if p.IsRunComplete("run-1") {
		t.Fatal("IsRunComplete: want false — run-1 was never sealed, more workers may still join")
	}
}

// Two runs never interfere with each other's completion detection.
func TestSwarmProjection_IsRunComplete_FalseWhilePending(t *testing.T) {
	p := NewSwarmProjection()
	w1, w2 := mustWorker(t, "w1"), mustWorker(t, "w2")

	if err := p.Apply(runEvt(w1, "run-1", swarm.EventWorkerStarted)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if err := p.Apply(runEvt(w1, "run-1", swarm.EventWorkerCompleted)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if err := p.Apply(runEvt(w2, "run-2", swarm.EventWorkerStarted)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	p.MarkRunSealed("run-1")
	p.MarkRunSealed("run-2")
	if !p.IsRunComplete("run-1") {
		t.Fatal("IsRunComplete(run-1): want true — its only worker is done")
	}
	if p.IsRunComplete("run-2") {
		t.Fatal("IsRunComplete(run-2): want false — its only worker is still active")
	}
}

// TryMarkRunCompleted returns true only the first time it is called for a
// runID that is actually complete (sealed + all workers terminal).
func TestSwarmProjection_TryMarkRunCompleted_OnlyFirstCallTrue(t *testing.T) {
	p := NewSwarmProjection()
	w1 := mustWorker(t, "w1")

	if err := p.Apply(runEvt(w1, "run-1", swarm.EventWorkerStarted)); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if p.TryMarkRunCompleted("run-1") {
		t.Fatal("TryMarkRunCompleted: want false — run-1 is not sealed and w1 is still active")
	}

	if err := p.Apply(runEvt(w1, "run-1", swarm.EventWorkerCompleted)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if p.TryMarkRunCompleted("run-1") {
		t.Fatal("TryMarkRunCompleted: want false — run-1 is still not sealed")
	}

	p.MarkRunSealed("run-1")
	if !p.TryMarkRunCompleted("run-1") {
		t.Fatal("TryMarkRunCompleted: want true — sealed and every worker terminal")
	}
	if p.TryMarkRunCompleted("run-1") {
		t.Fatal("TryMarkRunCompleted: want false on second call for the same runID")
	}
}

// ForgetRun clears grouping bookkeeping but must not affect worker status
// reported by Snapshot (swarm.status must keep reporting a worker's final
// state after its run is forgotten).
func TestSwarmProjection_ForgetRun_PreservesWorkerStatus(t *testing.T) {
	p := NewSwarmProjection()
	w1 := mustWorker(t, "w1")

	if err := p.Apply(runEvt(w1, "run-1", swarm.EventWorkerStarted)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if err := p.Apply(runEvt(w1, "run-1", swarm.EventWorkerCompleted)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	p.MarkRunSealed("run-1")
	if !p.TryMarkRunCompleted("run-1") {
		t.Fatal("TryMarkRunCompleted: want true before ForgetRun")
	}

	p.ForgetRun("run-1")

	if got := p.Snapshot()["w1"]; got != swarm.StatusDone {
		t.Errorf("Snapshot()[w1] = %q, want %q to survive ForgetRun", got, swarm.StatusDone)
	}
	// The run's bookkeeping is gone — re-sealing and re-applying a fresh
	// worker under the same runID (a new run reusing the string) starts clean.
	if p.IsRunComplete("run-1") {
		t.Fatal("IsRunComplete: want false immediately after ForgetRun — membership was cleared")
	}
}

func TestSwarmProjection_RunSummaries_GroupsWorkersByRun(t *testing.T) {
	p := NewSwarmProjection()
	w1, w2, w3 := mustWorker(t, "w1"), mustWorker(t, "w2"), mustWorker(t, "w3")

	// run-1: two workers, one terminal (w1 done), one still active (w2).
	if err := p.Apply(runEvt(w1, "run-1", swarm.EventWorkerStarted)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if err := p.Apply(runEvt(w1, "run-1", swarm.EventWorkerCompleted)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if err := p.Apply(runEvt(w2, "run-1", swarm.EventWorkerStarted)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	p.MarkRunSealed("run-1")

	// run-2: one worker, unsealed.
	if err := p.Apply(runEvt(w3, "run-2", swarm.EventWorkerStarted)); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	byRun := map[string]RunSummary{}
	for _, s := range p.RunSummaries() {
		byRun[s.RunID] = s
	}

	if len(byRun) != 2 {
		t.Fatalf("RunSummaries: got %d runs, want 2: %+v", len(byRun), byRun)
	}
	if got := byRun["run-1"]; got.Workers != 2 || got.Terminal != 1 || !got.Sealed {
		t.Errorf("run-1 summary = %+v, want Workers=2 Terminal=1 Sealed=true", got)
	}
	if got := byRun["run-2"]; got.Workers != 1 || got.Terminal != 0 || got.Sealed {
		t.Errorf("run-2 summary = %+v, want Workers=1 Terminal=0 Sealed=false", got)
	}
}

// MarkRunTornDown (forced teardown, CD-SWARM-RUN-OBSERVABILITY) must prevent
// a run from being resurrected by a worker's later real completion event —
// unlike ForgetRun, which is only safe when every known worker is already
// terminal, a forced teardown can target a run with a still-active worker.
func TestSwarmProjection_MarkRunTornDown_PreventsResurrectionByLaterEvent(t *testing.T) {
	p := NewSwarmProjection()
	w1 := mustWorker(t, "w1")

	if err := p.Apply(runEvt(w1, "run-1", swarm.EventWorkerStarted)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	p.MarkRunSealed("run-1")

	// Force teardown while w1 is still active (not terminal) — the scenario
	// ForgetRun cannot safely handle.
	p.MarkRunTornDown("run-1")

	// w1 later reports a real completion — this must NOT resurrect run-1 as
	// pending/unsealed.
	if err := p.Apply(runEvt(w1, "run-1", swarm.EventWorkerCompleted)); err != nil {
		t.Fatalf("Apply (post-teardown completion): %v", err)
	}

	found := false
	for _, s := range p.RunSummaries() {
		if s.RunID == "run-1" {
			found = true
			if !s.Sealed {
				t.Errorf("run-1 summary after teardown+late completion = %+v, want Sealed=true (must never un-tombstone)", s)
			}
		}
	}
	if !found {
		t.Fatal("run-1 must remain visible in RunSummaries after teardown — tombstoned, not erased")
	}
	if p.TryMarkRunCompleted("run-1") {
		t.Error("TryMarkRunCompleted: want false forever after MarkRunTornDown, even once every worker is genuinely terminal")
	}
}
