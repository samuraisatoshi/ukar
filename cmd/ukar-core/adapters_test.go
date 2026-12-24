package main

import (
	"context"
	"testing"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// fakeRunCompletionNotifier records every NotifyRunCompleted call.
type fakeRunCompletionNotifier struct {
	notified []string
}

func (f *fakeRunCompletionNotifier) NotifyRunCompleted(_ context.Context, runID string) error {
	f.notified = append(f.notified, runID)
	return nil
}

func TestSwarmTapEmitter_NotifiesExactlyOnceWhenRunCompletes(t *testing.T) {
	inner := swarm.NewInMemoryEmitter()
	defer inner.Close()
	proj := swarmapp.NewSwarmProjection()
	notifier := &fakeRunCompletionNotifier{}
	tap := &swarmTapEmitter{inner: inner, proj: proj, finisher: swarmapp.NewRunFinisher(proj, notifier)}

	w1, _ := swarm.NewWorkerID("w1")
	w2, _ := swarm.NewWorkerID("w2")
	ctx := context.Background()

	events := []swarm.SwarmEvent{
		{WorkerID: w1, RunID: "run-1", Kind: swarm.EventWorkerStarted},
		{WorkerID: w2, RunID: "run-1", Kind: swarm.EventWorkerStarted},
		{WorkerID: w1, RunID: "run-1", Kind: swarm.EventWorkerCompleted},
	}
	for _, ev := range events {
		if err := tap.Emit(ctx, ev); err != nil {
			t.Fatalf("Emit(%+v): %v", ev, err)
		}
	}
	if len(notifier.notified) != 0 {
		t.Fatalf("notifier fired before run-1 fully completed: %v", notifier.notified)
	}

	// Not yet sealed — even once w2 also completes, the run must not be
	// treated as complete (the orchestrator may still add more workers).
	if err := tap.Emit(ctx, swarm.SwarmEvent{WorkerID: w2, RunID: "run-1", Kind: swarm.EventWorkerCompleted}); err != nil {
		t.Fatalf("Emit(w2 completed): %v", err)
	}
	if len(notifier.notified) != 0 {
		t.Fatalf("notifier fired before run-1 was sealed: %v", notifier.notified)
	}

	// Every worker already ended, so no worker event will come. The seal call
	// runs the same finisher as the tap and must notify exactly once.
	if done, err := tap.finisher.Seal(ctx, "run-1"); !done || err != nil {
		t.Fatalf("Seal after the last worker ended = %v, %v; want true, nil", done, err)
	}
	if len(notifier.notified) != 1 || notifier.notified[0] != "run-1" {
		t.Fatalf("notifier.notified = %v, want exactly [run-1]", notifier.notified)
	}
}

func TestSwarmTapEmitter_NeverNotifiesForIncompleteRun(t *testing.T) {
	inner := swarm.NewInMemoryEmitter()
	defer inner.Close()
	proj := swarmapp.NewSwarmProjection()
	notifier := &fakeRunCompletionNotifier{}
	tap := &swarmTapEmitter{inner: inner, proj: proj, finisher: swarmapp.NewRunFinisher(proj, notifier)}

	w1, _ := swarm.NewWorkerID("w1")
	w2, _ := swarm.NewWorkerID("w2")
	ctx := context.Background()

	proj.MarkRunSealed("run-1")
	for _, ev := range []swarm.SwarmEvent{
		{WorkerID: w1, RunID: "run-1", Kind: swarm.EventWorkerStarted},
		{WorkerID: w2, RunID: "run-1", Kind: swarm.EventWorkerStarted},
		{WorkerID: w1, RunID: "run-1", Kind: swarm.EventWorkerCompleted},
	} {
		if err := tap.Emit(ctx, ev); err != nil {
			t.Fatalf("Emit(%+v): %v", ev, err)
		}
	}
	if len(notifier.notified) != 0 {
		t.Fatalf("notifier fired while w2 is still active: %v", notifier.notified)
	}
}

// The core scenario this card exists to fix: workers started one at a time,
// sealed only after the LAST one starts. Notification must fire exactly once,
// only after both the seal and every worker's completion have happened.
func TestSwarmTapEmitter_SealedRun_NotifiesOnceAfterAllWorkersComplete(t *testing.T) {
	inner := swarm.NewInMemoryEmitter()
	defer inner.Close()
	proj := swarmapp.NewSwarmProjection()
	notifier := &fakeRunCompletionNotifier{}
	tap := &swarmTapEmitter{inner: inner, proj: proj, finisher: swarmapp.NewRunFinisher(proj, notifier)}

	w1, _ := swarm.NewWorkerID("w1")
	w2, _ := swarm.NewWorkerID("w2")
	ctx := context.Background()

	// w1 starts and finishes BEFORE w2 even starts — the flawed
	// "unsealed = complete" semantics this card fixes would have fired here.
	mustEmit := func(ev swarm.SwarmEvent) {
		t.Helper()
		if err := tap.Emit(ctx, ev); err != nil {
			t.Fatalf("Emit(%+v): %v", ev, err)
		}
	}
	mustEmit(swarm.SwarmEvent{WorkerID: w1, RunID: "run-1", Kind: swarm.EventWorkerStarted})
	mustEmit(swarm.SwarmEvent{WorkerID: w1, RunID: "run-1", Kind: swarm.EventWorkerCompleted})
	if len(notifier.notified) != 0 {
		t.Fatalf("notifier fired after only w1 finished, before w2 even started: %v", notifier.notified)
	}

	mustEmit(swarm.SwarmEvent{WorkerID: w2, RunID: "run-1", Kind: swarm.EventWorkerStarted})
	proj.MarkRunSealed("run-1")
	mustEmit(swarm.SwarmEvent{WorkerID: w2, RunID: "run-1", Kind: swarm.EventWorkerCompleted})

	if len(notifier.notified) != 1 || notifier.notified[0] != "run-1" {
		t.Fatalf("notifier.notified = %v, want exactly one call with run-1 after sealing + w2 completing", notifier.notified)
	}
}
