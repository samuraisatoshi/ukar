package swarmapp

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

const raceRounds = 30

// endsOnce checks exactly one terminal event and no left session or worktree.
func endsOnce(t *testing.T, r *sessionRig) swarm.SwarmEvent {
	t.Helper()
	ev := r.waitTerminal(t, "w1")
	r.waitWatchers(t)
	time.Sleep(5 * time.Millisecond) // a late duplicate would show now
	if n := len(r.em.terminals("w1")); n != 1 {
		t.Fatalf("%d terminal events, want exactly 1: %+v", n, r.em.terminals("w1"))
	}
	if r.sess.live() != 0 || r.prov.has("w1") {
		t.Fatal("the session or the worktree is left after the end")
	}
	return ev
}

func TestSessionTimeout_FailsWithReasonTimeout_EvenWhenAbortReadsInterrupted(t *testing.T) {
	r := newSessionRig(t, 20*time.Millisecond)
	r.sess.abortEnds = OutcomeInterrupted
	if err := r.start(t, "w1", "run-1"); err != nil {
		t.Fatal(err)
	}
	ev := endsOnce(t, r)
	if ev.Kind != swarm.EventWorkerFailed || !strings.HasPrefix(ev.Err, "timeout") {
		t.Fatalf("terminal = %s %q, want worker-failed with reason timeout", ev.Kind, ev.Err)
	}
	if !r.sess.hasCall("abort:ses_1") {
		t.Fatal("the timeout must abort the running session")
	}
}

func TestSessionRace_TimeoutVsSessionEnd_OneTerminalEvent(t *testing.T) {
	for i := 0; i < raceRounds; i++ {
		r := newSessionRig(t, 3*time.Millisecond)
		if err := r.start(t, "w1", "run-1"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(i%5) * time.Millisecond)
		r.sess.finish("ses_1", SessionEnd{Outcome: OutcomeSucceeded})
		ev := endsOnce(t, r)
		if ev.Kind == swarm.EventWorkerFailed && !strings.HasPrefix(ev.Err, "timeout") {
			t.Fatalf("round %d: failed with %q, want timeout or completed", i, ev.Err)
		}
	}
}

func TestSessionRace_TimeoutVsExternalComplete_OneTerminalEvent(t *testing.T) {
	for i := 0; i < raceRounds; i++ {
		r := newSessionRig(t, 3*time.Millisecond)
		if err := r.start(t, "w1", "run-1"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(i%5) * time.Millisecond)
		err := r.svc.CompleteWorker(context.Background(), "w1", "run-1", swarm.NewCardRef("CD-1"))
		ev := endsOnce(t, r)
		switch {
		case err == nil && ev.Kind != swarm.EventWorkerCompleted:
			t.Fatalf("round %d: complete returned nil but the event is %s %q", i, ev.Kind, ev.Err)
		case err != nil && (!errors.Is(err, ErrWorkerBusy) || !strings.HasPrefix(ev.Err, "timeout")):
			t.Fatalf("round %d: complete = %v, event %s %q; want ErrWorkerBusy and a timeout", i, err, ev.Kind, ev.Err)
		}
	}
}

func TestSessionRace_SessionEndVsExternalFail_OneTerminalEvent(t *testing.T) {
	for i := 0; i < raceRounds; i++ {
		r := newSessionRig(t, time.Minute)
		if err := r.start(t, "w1", "run-1"); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var failErr error
		wg.Add(2)
		go func() { defer wg.Done(); r.sess.finish("ses_1", SessionEnd{Outcome: OutcomeSucceeded}) }()
		go func() { defer wg.Done(); failErr = r.svc.FailWorker(context.Background(), "w1", "run-1", "stop") }()
		wg.Wait()
		ev := endsOnce(t, r)
		if failErr == nil && (ev.Kind != swarm.EventWorkerFailed || ev.Err != "stop") {
			t.Fatalf("round %d: fail returned nil but the event is %s %q", i, ev.Kind, ev.Err)
		}
		if failErr != nil && !errors.Is(failErr, ErrWorkerBusy) {
			t.Fatalf("round %d: fail = %v, want nil or ErrWorkerBusy", i, failErr)
		}
	}
}

func TestSessionEnd_AbortAndDeleteFail_LoggedWithSessionID_EndsOnce(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&lockedWriter{w: &buf, mu: &mu}, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	r := newSessionRig(t, 10*time.Millisecond)
	r.sess.abortErr, r.sess.deleteErr = errors.New("abort refused"), errors.New("delete refused")
	if err := r.start(t, "w1", "run-1"); err != nil {
		t.Fatal(err)
	}
	ev := r.waitTerminal(t, "w1")
	r.waitWatchers(t)
	if n := len(r.em.terminals("w1")); n != 1 || !strings.HasPrefix(ev.Err, "timeout") {
		t.Fatalf("terminal events = %d (%q), want exactly one timeout", n, ev.Err)
	}
	mu.Lock()
	logs := buf.String()
	mu.Unlock()
	for _, want := range []string{"abort of the worker session failed", "delete of the worker session failed", "session=ses_1"} {
		if !strings.Contains(logs, want) {
			t.Errorf("log has no %q:\n%s", want, logs)
		}
	}
}

type lockedWriter struct {
	w  *bytes.Buffer
	mu *sync.Mutex
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func TestSessionEnd_SameKindTwice_IsIdempotent_OtherKindIsBusy(t *testing.T) {
	r := newSessionRig(t, time.Minute)
	ctx := context.Background()
	if err := r.start(t, "w1", "run-1"); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.CompleteWorker(ctx, "w1", "run-1", swarm.NewCardRef("CD-1")); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.CompleteWorker(ctx, "w1", "run-1", swarm.NewCardRef("CD-1")); err != nil {
		t.Fatalf("second complete = %v, want nil (idempotent)", err)
	}
	if err := r.svc.FailWorker(ctx, "w1", "run-1", "late"); !errors.Is(err, ErrWorkerBusy) {
		t.Fatalf("fail after complete = %v, want ErrWorkerBusy", err)
	}
	endsOnce(t, r)
	if sid, ok := r.svc.WorkerSession("w1"); !ok || sid != "ses_1" {
		t.Fatalf("the session id must stay readable after the end, got %q %v", sid, ok)
	}
}

func TestSessionEnd_FailTwice_IsIdempotent_CompleteAfterIsBusy(t *testing.T) {
	r := newSessionRig(t, time.Minute)
	ctx := context.Background()
	if err := r.start(t, "w1", "run-1"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := r.svc.FailWorker(ctx, "w1", "run-1", "stop"); err != nil {
			t.Fatalf("fail #%d = %v, want nil", i+1, err)
		}
	}
	if err := r.svc.CompleteWorker(ctx, "w1", "run-1", swarm.CardRef{}); !errors.Is(err, ErrWorkerBusy) {
		t.Fatalf("complete after fail = %v, want ErrWorkerBusy", err)
	}
	endsOnce(t, r)
}

// The tombstones of a run go when the run completes (the finisher forgets it).
func TestRegistry_TombstonesPrunedWhenRunCompletes(t *testing.T) {
	r := newSessionRig(t, time.Minute)
	ctx := context.Background()
	if err := r.start(t, "w1", "run-1"); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.CompleteWorker(ctx, "w1", "run-1", swarm.CardRef{}); err != nil {
		t.Fatal(err)
	}
	if _, _, res := r.svc.registry.claim("w1"); res != claimEnded {
		t.Fatalf("before the run completes the tombstone must exist, claim = %v", res)
	}
	if _, err := r.finisher.Seal(ctx, "run-1"); err != nil {
		t.Fatal(err)
	}
	r.svc.registry.mu.Lock()
	n := len(r.svc.registry.ended)
	r.svc.registry.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d tombstones left after the run completed, want 0", n)
	}
	if _, ok := r.svc.WorkerSession("w1"); ok {
		t.Fatal("the forgotten run must not keep a session id")
	}
}

// AC7: a register that meets a stopping server waits for the stop to end and
// then starts a new server; it never uses the stopping one.
func TestRegistry_RegisterVsLastUnregisterAndStop(t *testing.T) {
	r := newSessionRig(t, time.Minute)
	r.srv.stopGate, r.srv.stopStarted = make(chan struct{}), make(chan struct{})
	ctx := context.Background()
	if err := r.svc.StartWorker(ctx, "w1", "feat/a", "run-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.finisher.Seal(ctx, "run-1"); err != nil {
		t.Fatal(err)
	}
	go func() { _ = r.svc.CompleteWorker(ctx, "w1", "run-1", swarm.CardRef{}) }()
	<-r.srv.stopStarted
	started := make(chan error, 1)
	go func() { started <- r.svc.StartWorker(ctx, "w2", "feat/b", "run-1") }()
	select {
	case err := <-started:
		t.Fatalf("the register did not wait for the stop: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(r.srv.stopGate)
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	log := strings.Join(r.srv.events(), " ")
	if !strings.HasSuffix(log, "stop-begin:run-1 stop-end:run-1 ensure:run-1") {
		t.Fatalf("server log = %q, want the new ensure strictly after the stop end", log)
	}
	if !r.srv.isListening("run-1") {
		t.Fatal("w2 must run on a new server")
	}
}

// AC7: with two workers, one still preparing its session, the run completion
// must not stop the server; the last unregister stops it.
func TestRegistry_PreparingWorkerKeepsServerUp(t *testing.T) {
	r := newSessionRig(t, time.Minute)
	ctx := context.Background()
	if err := r.svc.StartWorker(ctx, "w1", "feat/a", "run-1"); err != nil {
		t.Fatal(err)
	}
	r.sess.createGate = make(chan struct{})
	started := make(chan error, 1)
	go func() { started <- r.start(t, "w2", "run-1") }()
	waitFor(t, func() bool { return r.prov.has("w2") })
	if _, err := r.finisher.Seal(ctx, "run-1"); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.CompleteWorker(ctx, "w1", "run-1", swarm.CardRef{}); err != nil {
		t.Fatal(err)
	}
	if !r.srv.isListening("run-1") {
		t.Fatal("the server stopped while w2 prepares its session")
	}
	close(r.sess.createGate)
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	r.sess.finish("ses_1", SessionEnd{Outcome: OutcomeSucceeded})
	r.waitTerminal(t, "w2")
	waitFor(t, func() bool { return !r.srv.isListening("run-1") })
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 3 s")
		}
		time.Sleep(2 * time.Millisecond)
	}
}
