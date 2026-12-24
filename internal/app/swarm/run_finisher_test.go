package swarmapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

type recordingNotifier struct {
	calls []string
	err   error
}

func (n *recordingNotifier) NotifyRunCompleted(_ context.Context, runID string) error {
	n.calls = append(n.calls, runID)
	return n.err
}

func applyEvent(t *testing.T, p *SwarmProjection, worker, run string, kind swarm.EventKind) {
	t.Helper()
	wid, err := swarm.NewWorkerID(worker)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Apply(swarm.SwarmEvent{WorkerID: wid, RunID: run, Kind: kind}); err != nil {
		t.Fatalf("apply %s for %s: %v", kind, worker, err)
	}
}

// Order 1: the last worker ends before the seal. The seal must finish the run.
func TestRunFinisher_SealAfterLastWorkerEnded_FinishesRun(t *testing.T) {
	p := NewSwarmProjection()
	n := &recordingNotifier{}
	f := NewRunFinisher(p, n)
	applyEvent(t, p, "w1", "run-1", swarm.EventWorkerStarted)
	applyEvent(t, p, "w1", "run-1", swarm.EventWorkerCompleted)
	if done, err := f.Check(context.Background(), "run-1"); done || err != nil {
		t.Fatalf("Check before the seal = %v, %v; want false, nil", done, err)
	}
	done, err := f.Seal(context.Background(), "run-1")
	if !done || err != nil || len(n.calls) != 1 || n.calls[0] != "run-1" {
		t.Fatalf("Seal = %v, %v; notified %v; want true, nil, [run-1]", done, err, n.calls)
	}
}

// Order 2: the seal comes first. Worker events finish the run, and only the last one does.
func TestRunFinisher_SealBeforeWorkersEnd_FinishesOnLastWorkerOnly(t *testing.T) {
	p := NewSwarmProjection()
	n := &recordingNotifier{}
	f := NewRunFinisher(p, n)
	applyEvent(t, p, "w1", "run-1", swarm.EventWorkerStarted)
	applyEvent(t, p, "w2", "run-1", swarm.EventWorkerStarted)
	if done, err := f.Seal(context.Background(), "run-1"); done || err != nil {
		t.Fatalf("Seal with two active workers = %v, %v; want false, nil", done, err)
	}
	applyEvent(t, p, "w1", "run-1", swarm.EventWorkerCompleted)
	if done, _ := f.Check(context.Background(), "run-1"); done || len(n.calls) != 0 {
		t.Fatalf("run finished while w2 is active: done=%v notified=%v", done, n.calls)
	}
	applyEvent(t, p, "w2", "run-1", swarm.EventWorkerFailed)
	if done, err := f.Check(context.Background(), "run-1"); !done || err != nil || len(n.calls) != 1 {
		t.Fatalf("Check after the last worker = %v, %v; notified %v; want true, nil, one call", done, err, n.calls)
	}
}

func TestRunFinisher_NotifiesExactlyOnce(t *testing.T) {
	p := NewSwarmProjection()
	n := &recordingNotifier{}
	f := NewRunFinisher(p, n)
	applyEvent(t, p, "w1", "run-1", swarm.EventWorkerStarted)
	applyEvent(t, p, "w1", "run-1", swarm.EventWorkerCompleted)
	for i := 0; i < 3; i++ {
		_, _ = f.Seal(context.Background(), "run-1")
	}
	if len(n.calls) != 1 {
		t.Fatalf("notified %d times, want exactly once", len(n.calls))
	}
}

func TestRunFinisher_NotifierError_IsReturnedAndLatchIsSpent(t *testing.T) {
	p := NewSwarmProjection()
	boom := errors.New("stop failed")
	n := &recordingNotifier{err: boom}
	f := NewRunFinisher(p, n)
	applyEvent(t, p, "w1", "run-1", swarm.EventWorkerStarted)
	applyEvent(t, p, "w1", "run-1", swarm.EventWorkerCompleted)
	done, err := f.Seal(context.Background(), "run-1")
	if !done || !errors.Is(err, boom) {
		t.Fatalf("Seal = %v, %v; want true and the notifier error", done, err)
	}
	if done, _ := f.Check(context.Background(), "run-1"); done || len(n.calls) != 1 {
		t.Fatalf("a second Check must not notify again: done=%v calls=%v", done, n.calls)
	}
}

func TestRunFinisher_EmptyRunID_IsIgnored(t *testing.T) {
	f := NewRunFinisher(NewSwarmProjection(), &recordingNotifier{})
	if done, err := f.Check(context.Background(), ""); done || err != nil {
		t.Fatalf("Check(\"\") = %v, %v; want false, nil", done, err)
	}
}
