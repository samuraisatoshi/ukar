package swarmapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// collect subscribes to wid and returns a function that drains the single event
// expected on the channel, failing if none arrives promptly.
func collect(t *testing.T, e *swarm.InMemoryEmitter, wid string) func() swarm.SwarmEvent {
	t.Helper()
	id, err := swarm.NewWorkerID(wid)
	if err != nil {
		t.Fatalf("NewWorkerID(%q): %v", wid, err)
	}
	ch, _ := e.Subscribe(id)
	return func() swarm.SwarmEvent {
		t.Helper()
		select {
		case ev := <-ch:
			return ev
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for event for worker %q", wid)
			return swarm.SwarmEvent{}
		}
	}
}

// AC1: StartWorker provisions a worktree and emits worker-started carrying runID.
func TestStartWorkerProvisionsAndEmits(t *testing.T) {
	port := &fakeWorktreePort{}
	emitter := swarm.NewInMemoryEmitter()
	defer emitter.Close()
	svc := NewSwarmService(newTestProvisioner(port), emitter)
	next := collect(t, emitter, "w1")

	if err := svc.StartWorker(context.Background(), "w1", "feat/x", "run-1"); err != nil {
		t.Fatalf("StartWorker: %v", err)
	}
	if len(port.added) != 1 || port.added[0].branch != "feat/x" {
		t.Fatalf("Provision not invoked as expected: %+v", port.added)
	}
	if ev := next(); ev.Kind != swarm.EventWorkerStarted || ev.WorkerID.String() != "w1" || ev.RunID != "run-1" {
		t.Fatalf("event = %+v, want worker-started for w1 with runID run-1", ev)
	}
}

// AC1: CompleteWorker releases the worktree and emits worker-completed with card.
func TestCompleteWorkerReleasesAndEmits(t *testing.T) {
	port := &fakeWorktreePort{}
	emitter := swarm.NewInMemoryEmitter()
	defer emitter.Close()
	svc := NewSwarmService(newTestProvisioner(port), emitter)
	next := collect(t, emitter, "w1")

	if err := svc.StartWorker(context.Background(), "w1", "feat/x", "run-1"); err != nil {
		t.Fatalf("StartWorker: %v", err)
	}
	_ = next() // drain worker-started

	if err := svc.CompleteWorker(context.Background(), "w1", "run-1", swarm.NewCardRef("CD-1")); err != nil {
		t.Fatalf("CompleteWorker: %v", err)
	}
	if len(port.removed) != 1 {
		t.Fatalf("Release not invoked: removed=%v", port.removed)
	}
	ev := next()
	if ev.Kind != swarm.EventWorkerCompleted || ev.CardRef.String() != "CD-1" || ev.RunID != "run-1" {
		t.Fatalf("event = %+v, want worker-completed carrying CD-1 and runID run-1", ev)
	}
}

// AC2: FailWorker releases the worktree and emits worker-failed carrying reason.
func TestFailWorkerReleasesAndEmits(t *testing.T) {
	port := &fakeWorktreePort{}
	emitter := swarm.NewInMemoryEmitter()
	defer emitter.Close()
	svc := NewSwarmService(newTestProvisioner(port), emitter)
	next := collect(t, emitter, "w1")

	if err := svc.StartWorker(context.Background(), "w1", "feat/x", "run-1"); err != nil {
		t.Fatalf("StartWorker: %v", err)
	}
	_ = next() // drain worker-started

	if err := svc.FailWorker(context.Background(), "w1", "run-1", "build broke"); err != nil {
		t.Fatalf("FailWorker: %v", err)
	}
	if len(port.removed) != 1 {
		t.Fatalf("Release not invoked: removed=%v", port.removed)
	}
	ev := next()
	if ev.Kind != swarm.EventWorkerFailed || ev.Err != "build broke" || ev.RunID != "run-1" {
		t.Fatalf("event = %+v, want worker-failed carrying reason and runID run-1", ev)
	}
}

// AC2: a Provision failure propagates and emits no event.
func TestStartWorkerProvisionFailureEmitsNothing(t *testing.T) {
	port := &fakeWorktreePort{addErr: errors.New("boom")}
	emitter := swarm.NewInMemoryEmitter()
	defer emitter.Close()
	svc := NewSwarmService(newTestProvisioner(port), emitter)

	id, _ := swarm.NewWorkerID("w1")
	ch, _ := emitter.Subscribe(id)

	if err := svc.StartWorker(context.Background(), "w1", "feat/x", "run-1"); err == nil {
		t.Fatal("StartWorker: expected provision error, got nil")
	}
	select {
	case ev := <-ch:
		t.Fatalf("event emitted despite provision failure: %+v", ev)
	case <-time.After(100 * time.Millisecond):
		// no event — correct.
	}
}

// An invalid workerID is rejected before any side effect occurs.
func TestStartWorkerRejectsEmptyWorkerID(t *testing.T) {
	port := &fakeWorktreePort{}
	emitter := swarm.NewInMemoryEmitter()
	defer emitter.Close()
	svc := NewSwarmService(newTestProvisioner(port), emitter)

	if err := svc.StartWorker(context.Background(), "  ", "feat/x", "run-1"); err == nil {
		t.Fatal("expected error for empty workerID")
	}
	if len(port.added) != 0 {
		t.Fatalf("Provision invoked despite invalid workerID: %+v", port.added)
	}
}

// runID is required — an empty value is rejected before any side effect.
func TestStartWorkerRejectsEmptyRunID(t *testing.T) {
	port := &fakeWorktreePort{}
	emitter := swarm.NewInMemoryEmitter()
	defer emitter.Close()
	svc := NewSwarmService(newTestProvisioner(port), emitter)

	if err := svc.StartWorker(context.Background(), "w1", "feat/x", ""); err == nil {
		t.Fatal("expected error for empty runID")
	}
	if len(port.added) != 0 {
		t.Fatalf("Provision invoked despite missing runID: %+v", port.added)
	}
}

// fakeOpenCodeServerStarter records EnsureServer calls and can be scripted to fail.
type fakeOpenCodeServerStarter struct {
	calls []string
	err   error
}

func (f *fakeOpenCodeServerStarter) EnsureServer(_ context.Context, runID string) (int, string, error) {
	f.calls = append(f.calls, runID)
	if f.err != nil {
		return 0, "", f.err
	}
	return 4096, "secret", nil
}

// EP-SWARM-OPENCODE-BACKEND: StartWorker calls EnsureServer before provisioning.
func TestStartWorkerEnsuresOpenCodeServerBeforeProvisioning(t *testing.T) {
	port := &fakeWorktreePort{}
	emitter := swarm.NewInMemoryEmitter()
	defer emitter.Close()
	starter := &fakeOpenCodeServerStarter{}
	svc := NewSwarmService(newTestProvisioner(port), emitter).WithOpenCodeServerStarter(starter)
	next := collect(t, emitter, "w1")

	if err := svc.StartWorker(context.Background(), "w1", "feat/x", "run-1"); err != nil {
		t.Fatalf("StartWorker: %v", err)
	}
	if len(starter.calls) != 1 || starter.calls[0] != "run-1" {
		t.Fatalf("EnsureServer calls = %v, want exactly one call for run-1", starter.calls)
	}
	_ = next()
}

// A EnsureServer failure must leave no partial side effect: no worktree
// provisioned, no event emitted — same failure discipline as Provision itself.
func TestStartWorkerEnsureServerFailureEmitsNothingAndDoesNotProvision(t *testing.T) {
	port := &fakeWorktreePort{}
	emitter := swarm.NewInMemoryEmitter()
	defer emitter.Close()
	starter := &fakeOpenCodeServerStarter{err: errors.New("port already in use")}
	svc := NewSwarmService(newTestProvisioner(port), emitter).WithOpenCodeServerStarter(starter)

	id, _ := swarm.NewWorkerID("w1")
	ch, _ := emitter.Subscribe(id)

	if err := svc.StartWorker(context.Background(), "w1", "feat/x", "run-1"); err == nil {
		t.Fatal("StartWorker: expected EnsureServer error, got nil")
	}
	if len(port.added) != 0 {
		t.Fatalf("Provision invoked despite EnsureServer failure: %+v", port.added)
	}
	select {
	case ev := <-ch:
		t.Fatalf("event emitted despite EnsureServer failure: %+v", ev)
	case <-time.After(100 * time.Millisecond):
		// no event — correct.
	}
}

// A nil OpenCodeServerStarter (the default) disables opencode-server wiring
// entirely — StartWorker behaves exactly as before this card.
func TestStartWorkerWithoutOpenCodeServerStarterBehavesUnchanged(t *testing.T) {
	port := &fakeWorktreePort{}
	emitter := swarm.NewInMemoryEmitter()
	defer emitter.Close()
	svc := NewSwarmService(newTestProvisioner(port), emitter)
	next := collect(t, emitter, "w1")

	if err := svc.StartWorker(context.Background(), "w1", "feat/x", "run-1"); err != nil {
		t.Fatalf("StartWorker: %v", err)
	}
	_ = next()
}
