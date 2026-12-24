package swarmapp

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// assertNoTrace checks the four effects a rejected start must not leave.
func assertNoTrace(t *testing.T, r *sessionRig, workerID, runID string) {
	t.Helper()
	if r.prov.has(workerID) {
		t.Error("a worktree is left after the failed start")
	}
	if evs := r.em.of(workerID); len(evs) != 0 {
		t.Errorf("events after the failed start: %+v", evs)
	}
	if n := r.sess.live(); n != 0 {
		t.Errorf("%d sessions are left after the failed start", n)
	}
	if r.srv.isListening(runID) {
		t.Error("the run server still listens after the failed start of its only worker")
	}
}

func TestSessionStart_PromptAccepted_StartsWatchesAndShowsSession(t *testing.T) {
	r := newSessionRig(t, time.Minute)
	if err := r.start(t, "w1", "run-1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	evs := r.em.of("w1")
	if len(evs) != 1 || evs[0].Kind != swarm.EventWorkerStarted {
		t.Fatalf("events = %+v, want one worker-started", evs)
	}
	if sid, ok := r.svc.WorkerSession("w1"); !ok || sid != "ses_1" {
		t.Fatalf("WorkerSession = %q %v, want ses_1", sid, ok)
	}
	r.sess.mu.Lock()
	s := r.sess.byID["ses_1"]
	title, dir := s.title, s.dir
	r.sess.mu.Unlock()
	if title != "ukar:run-1:w1" || dir != "/wt/w1" {
		t.Fatalf("session title %q dir %q, want the tag and the worktree", title, dir)
	}
	if !r.sess.hasCall("prompt:ses_1") {
		t.Fatal("the prompt was not sent")
	}
}

func TestSessionStart_CreateRejected_LeavesNothing(t *testing.T) {
	r := newSessionRig(t, time.Minute)
	r.sess.createErr = errors.New("HTTP 400 InvalidRequestError")
	if err := r.start(t, "w1", "run-1"); err == nil {
		t.Fatal("start: want the create rejection, got nil")
	}
	assertNoTrace(t, r, "w1", "run-1")
	if r.sess.hasCall("find:ukar:run-1:w1") {
		t.Error("a confirmed rejection must not need a reconcile by tag")
	}
}

func TestSessionStart_PromptRejected_LeavesNothing(t *testing.T) {
	r := newSessionRig(t, time.Minute)
	r.sess.promptErr = errors.New("HTTP 400 Missing key at [text]")
	if err := r.start(t, "w1", "run-1"); err == nil {
		t.Fatal("start: want the prompt rejection, got nil")
	}
	assertNoTrace(t, r, "w1", "run-1")
	if !r.sess.hasCall("delete:ses_1") {
		t.Error("the created session was not deleted")
	}
}

func TestSessionStart_CreateAnswerLost_FindsAbortsDeletesAndRollsBack(t *testing.T) {
	r := newSessionRig(t, time.Minute)
	r.sess.createErr, r.sess.createLost = errors.New("lost"), true
	err := r.start(t, "w1", "run-1")
	if !errors.Is(err, ErrSessionAnswerLost) {
		t.Fatalf("start error = %v, want ErrSessionAnswerLost", err)
	}
	for _, c := range []string{"find:ukar:run-1:w1", "abort:ses_1", "delete:ses_1"} {
		if !r.sess.hasCall(c) {
			t.Errorf("call %q missing; calls = %v", c, r.sess.calls)
		}
	}
	assertNoTrace(t, r, "w1", "run-1")
}

func TestSessionStart_PromptAnswerLost_AbortsDeletesAndRollsBack(t *testing.T) {
	r := newSessionRig(t, time.Minute)
	r.sess.promptLost = true
	if err := r.start(t, "w1", "run-1"); !errors.Is(err, ErrSessionAnswerLost) {
		t.Fatalf("start error = %v, want ErrSessionAnswerLost", err)
	}
	if !r.sess.hasCall("abort:ses_1") {
		t.Error("a session whose prompt answer was lost may run: it must be aborted")
	}
	assertNoTrace(t, r, "w1", "run-1")
}

func TestSessionStart_EmitFails_RollsBack(t *testing.T) {
	r := newSessionRig(t, time.Minute)
	r.em.failKind = swarm.EventWorkerStarted
	if err := r.start(t, "w1", "run-1"); err == nil {
		t.Fatal("start: want the emit error, got nil")
	}
	assertNoTrace(t, r, "w1", "run-1")
}

func TestSessionStart_RejectionKeepsServerForOtherWorker(t *testing.T) {
	r := newSessionRig(t, time.Minute)
	if err := r.start(t, "w1", "run-1"); err != nil {
		t.Fatal(err)
	}
	r.sess.createErr = errors.New("HTTP 400")
	if err := r.start(t, "w2", "run-1"); err == nil {
		t.Fatal("start w2: want the rejection")
	}
	if !r.srv.isListening("run-1") {
		t.Fatal("the server stopped while w1 is registered")
	}
}

func TestSessionStart_NoPrompt_NoSession(t *testing.T) {
	r := newSessionRig(t, time.Minute)
	if err := r.svc.StartWorker(t.Context(), "w1", "feat/a", "run-1"); err != nil {
		t.Fatal(err)
	}
	if len(r.sess.calls) != 0 {
		t.Fatalf("a start without prompt called the session server: %v", r.sess.calls)
	}
	if _, ok := r.svc.WorkerSession("w1"); ok {
		t.Fatal("a worker without prompt must have no session")
	}
}

func TestSessionEnd_ThreeOutcomes(t *testing.T) {
	cases := []struct {
		end      SessionEnd
		kind     swarm.EventKind
		reasonIn string
	}{
		{SessionEnd{Outcome: OutcomeSucceeded}, swarm.EventWorkerCompleted, ""},
		{SessionEnd{Outcome: OutcomeFailed, ErrType: "provider.no-route", ErrMessage: "Model unavailable: p/m"}, swarm.EventWorkerFailed, "provider.no-route: Model unavailable: p/m"},
		{SessionEnd{Outcome: OutcomeInterrupted}, swarm.EventWorkerFailed, "interrupted"},
	}
	for _, c := range cases {
		t.Run(c.end.Outcome, func(t *testing.T) {
			r := newSessionRig(t, time.Minute)
			if err := r.start(t, "w1", "run-1"); err != nil {
				t.Fatal(err)
			}
			r.sess.finish("ses_1", c.end)
			ev := r.waitTerminal(t, "w1")
			r.waitWatchers(t)
			if ev.Kind != c.kind || !strings.Contains(ev.Err, c.reasonIn) {
				t.Fatalf("terminal = %s %q, want %s containing %q", ev.Kind, ev.Err, c.kind, c.reasonIn)
			}
			if n := len(r.em.terminals("w1")); n != 1 {
				t.Fatalf("%d terminal events, want 1", n)
			}
			if r.sess.live() != 0 || r.prov.has("w1") {
				t.Fatal("the session or the worktree is left after the end")
			}
			if r.sess.hasCall("abort:ses_1") {
				t.Error("a session that already ended must not be aborted")
			}
		})
	}
}
