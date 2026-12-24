package swarmapp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// fakeSess is one session of the stand-in session server.
type fakeSess struct {
	title, dir       string
	deleted, aborted bool
	end              chan SessionEnd
}

// fakeSessions is an in-memory WorkerSessions. Await blocks until finish.
type fakeSessions struct {
	mu                     sync.Mutex
	seq                    int
	byID                   map[string]*fakeSess
	createErr, promptErr   error
	createLost, promptLost bool
	createGate             chan struct{}
	abortErr, deleteErr    error
	abortEnds              string
	calls                  []string
}

func newFakeSessions() *fakeSessions { return &fakeSessions{byID: make(map[string]*fakeSess)} }

func (f *fakeSessions) record(c string) { f.calls = append(f.calls, c) }

func (f *fakeSessions) Create(ctx context.Context, req OpenSessionRequest) (string, error) {
	if f.createGate != nil {
		<-f.createGate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("create")
	if f.createErr != nil && !f.createLost {
		return "", f.createErr
	}
	f.seq++
	id := fmt.Sprintf("ses_%d", f.seq)
	f.byID[id] = &fakeSess{title: req.Tag.Title(), dir: req.Directory, end: make(chan SessionEnd, 1)}
	if f.createLost {
		return "", &LostAnswerError{Op: "create", Err: errors.New("connection reset")}
	}
	return id, nil
}

func (f *fakeSessions) Prompt(_ context.Context, _, id, _ string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("prompt:" + id)
	if f.promptLost {
		return 0, &LostAnswerError{Op: "prompt", Err: errors.New("timeout")}
	}
	if f.promptErr != nil {
		return 0, f.promptErr
	}
	return 1000, nil
}

func (f *fakeSessions) Await(ctx context.Context, _, id string, _ int64) (SessionEnd, error) {
	f.mu.Lock()
	s := f.byID[id]
	f.mu.Unlock()
	select {
	case e := <-s.end:
		return e, nil
	case <-ctx.Done():
		return SessionEnd{}, ctx.Err()
	}
}

// finish ends the run of a session with outcome (non-blocking).
func (f *fakeSessions) finish(id string, e SessionEnd) {
	f.mu.Lock()
	s := f.byID[id]
	f.mu.Unlock()
	select {
	case s.end <- e:
	default:
	}
}

func (f *fakeSessions) Abort(_ context.Context, _, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("abort:" + id)
	if f.abortErr != nil {
		return f.abortErr
	}
	if s := f.byID[id]; s != nil {
		s.aborted = true
		if f.abortEnds != "" {
			select {
			case s.end <- SessionEnd{Outcome: f.abortEnds}:
			default:
			}
		}
	}
	return nil
}

func (f *fakeSessions) Delete(_ context.Context, _, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("delete:" + id)
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if s := f.byID[id]; s != nil {
		s.deleted = true
	}
	return nil
}

func (f *fakeSessions) Find(_ context.Context, _ string, tag SessionTag) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("find:" + tag.Title())
	var ids []string
	for id, s := range f.byID {
		if s.title == tag.Title() && !s.deleted {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (f *fakeSessions) live() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, s := range f.byID {
		if !s.deleted {
			n++
		}
	}
	return n
}

func (f *fakeSessions) hasCall(c string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, x := range f.calls {
		if x == c {
			return true
		}
	}
	return false
}

// fakeServer is the run server: OpenCodeServerStarter and the stopper.
type fakeServer struct {
	mu          sync.Mutex
	listening   map[string]bool
	log         []string
	stopGate    chan struct{}
	stopStarted chan struct{}
}

func newFakeServer() *fakeServer { return &fakeServer{listening: make(map[string]bool)} }

func (f *fakeServer) EnsureServer(_ context.Context, runID string) (int, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log = append(f.log, "ensure:"+runID)
	f.listening[runID] = true
	return 4100, "pw", nil
}

func (f *fakeServer) NotifyRunCompleted(_ context.Context, runID string) error {
	f.mu.Lock()
	f.log = append(f.log, "stop-begin:"+runID)
	gate, started := f.stopGate, f.stopStarted
	f.mu.Unlock()
	if started != nil {
		close(started)
	}
	if gate != nil {
		<-gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listening[runID] = false
	f.log = append(f.log, "stop-end:"+runID)
	return nil
}

func (f *fakeServer) isListening(runID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.listening[runID]
}

func (f *fakeServer) events() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.log...)
}

// fakeProv provisions one directory per worker and tracks the live ones.
type fakeProv struct {
	mu   sync.Mutex
	live map[string]bool
}

func (p *fakeProv) Provision(_ context.Context, workerID, _ string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.live[workerID] = true
	return "/wt/" + workerID, nil
}

func (p *fakeProv) Release(_ context.Context, workerID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.live, workerID)
	return nil
}

func (p *fakeProv) has(workerID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.live[workerID]
}

// recEmitter records every event and runs the projection and the finisher,
// as the swarmTapEmitter of the composition root does.
type recEmitter struct {
	mu       sync.Mutex
	events   []swarm.SwarmEvent
	failKind swarm.EventKind
	proj     *SwarmProjection
	finisher *RunFinisher
}

func (e *recEmitter) Emit(ctx context.Context, ev swarm.SwarmEvent) error {
	e.mu.Lock()
	if e.failKind != "" && ev.Kind == e.failKind {
		e.mu.Unlock()
		return errors.New("broker down")
	}
	e.events = append(e.events, ev)
	e.mu.Unlock()
	if e.proj.Apply(ev) == nil {
		_, _ = e.finisher.Check(ctx, ev.RunID)
	}
	return nil
}

func (e *recEmitter) Subscribe(swarm.WorkerID) (<-chan swarm.SwarmEvent, func()) {
	return nil, func() {}
}
func (e *recEmitter) Close() {}

// of returns the events of one worker.
func (e *recEmitter) of(workerID string) []swarm.SwarmEvent {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []swarm.SwarmEvent
	for _, ev := range e.events {
		if ev.WorkerID.String() == workerID {
			out = append(out, ev)
		}
	}
	return out
}

// terminals returns the terminal events of one worker.
func (e *recEmitter) terminals(workerID string) []swarm.SwarmEvent {
	var out []swarm.SwarmEvent
	for _, ev := range e.of(workerID) {
		if ev.Kind == swarm.EventWorkerCompleted || ev.Kind == swarm.EventWorkerFailed {
			out = append(out, ev)
		}
	}
	return out
}

// sessionRig is a SwarmService with every session part wired to fakes.
type sessionRig struct {
	svc      *SwarmService
	sess     *fakeSessions
	srv      *fakeServer
	prov     *fakeProv
	em       *recEmitter
	finisher *RunFinisher
	cancel   context.CancelFunc
}

func newSessionRig(t *testing.T, timeout time.Duration) *sessionRig {
	t.Helper()
	base, cancel := context.WithCancel(context.Background())
	srv, sess := newFakeServer(), newFakeSessions()
	reg := NewWorkerRegistry(srv)
	proj := NewSwarmProjection()
	fin := NewRunFinisher(proj, reg)
	em := &recEmitter{proj: proj, finisher: fin}
	prov := &fakeProv{live: make(map[string]bool)}
	svc := NewSwarmService(prov, em).WithOpenCodeServerStarter(srv).WithWorkerSessions(base, sess, reg, timeout)
	r := &sessionRig{svc: svc, sess: sess, srv: srv, prov: prov, em: em, finisher: fin, cancel: cancel}
	t.Cleanup(func() { cancel(); r.waitWatchers(t) })
	return r
}

func (r *sessionRig) start(t *testing.T, workerID, runID string) error {
	t.Helper()
	return r.svc.StartWorkerWith(context.Background(), workerID, "feat/"+workerID, runID, StartOptions{Prompt: "do the card", ProviderID: "p", ModelID: "m"})
}

// waitWatchers fails the test when a watcher goroutine does not return.
func (r *sessionRig) waitWatchers(t *testing.T) {
	t.Helper()
	done := make(chan struct{})
	go func() { r.svc.watcher.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("a watcher goroutine did not return: goroutine leak")
	}
}

// waitTerminal waits until workerID has at least one terminal event.
func (r *sessionRig) waitTerminal(t *testing.T, workerID string) swarm.SwarmEvent {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ts := r.em.terminals(workerID); len(ts) > 0 {
			return ts[0]
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("worker %s: no terminal event within 3 s", workerID)
	return swarm.SwarmEvent{}
}
