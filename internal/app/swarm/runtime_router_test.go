package swarmapp

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

type stubSupervisor struct {
	mu      sync.Mutex
	ensured []string
	stopped []string
	err     error
}

func (s *stubSupervisor) EnsureBackend(_ context.Context, runID string, rt swarm.RuntimeKind) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.ensured = append(s.ensured, runID+":"+string(rt))
	return nil
}

func (s *stubSupervisor) StopBackend(_ context.Context, runID string, rt swarm.RuntimeKind) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = append(s.stopped, runID+":"+string(rt))
	return nil
}

func TestRuntimeRouter_DispatchesAcrossDriversAndCleansUp(t *testing.T) {
	ctx := context.Background()
	router := NewRuntimeRouter(swarm.RuntimeOpenCode)

	ocSup := &stubSupervisor{}
	ocSess := newFakeSessions()
	acpSup := &stubSupervisor{}
	acpSess := newFakeSessions()
	cliSess := newFakeSessions()
	remSess := newFakeSessions()

	router.RegisterDriver(RuntimeDriver{Kind: swarm.RuntimeOpenCode, Supervisor: ocSup, Sessions: ocSess})
	router.RegisterDriver(RuntimeDriver{Kind: swarm.RuntimeACP, Supervisor: acpSup, Sessions: acpSess})
	router.RegisterDriver(RuntimeDriver{Kind: swarm.RuntimeCLI, Sessions: cliSess})
	router.RegisterDriver(RuntimeDriver{Kind: swarm.RuntimeRemote, Sessions: remSess})

	if err := router.BindWorker("run-1", "w-acp", swarm.RuntimeACP); err != nil {
		t.Fatalf("BindWorker acp: %v", err)
	}
	if err := router.BindWorker("run-1", "w-cli", swarm.RuntimeCLI); err != nil {
		t.Fatalf("BindWorker cli: %v", err)
	}
	if err := router.BindWorker("run-1", "w-rem", swarm.RuntimeRemote); err != nil {
		t.Fatalf("BindWorker remote: %v", err)
	}
	if err := router.BindWorker("run-1", "w-bad", swarm.RuntimeKind("bogus")); !errors.Is(err, swarm.ErrUnsupportedRuntime) {
		t.Fatalf("want ErrUnsupportedRuntime, got %v", err)
	}

	if err := router.EnsureBackend(ctx, "run-1", swarm.RuntimeACP); err != nil {
		t.Fatalf("EnsureBackend acp: %v", err)
	}
	if err := router.EnsureBackend(ctx, "run-1", swarm.RuntimeOpenCode); err != nil {
		t.Fatalf("EnsureBackend opencode: %v", err)
	}

	idACP, err := router.Create(ctx, OpenSessionRequest{Tag: SessionTag{RunID: "run-1", WorkerID: "w-acp"}, Directory: "/tmp/wt1"})
	if err != nil {
		t.Fatalf("Create acp: %v", err)
	}
	idCLI, err := router.Create(ctx, OpenSessionRequest{Tag: SessionTag{RunID: "run-1", WorkerID: "w-cli"}, Directory: "/tmp/wt2"})
	if err != nil {
		t.Fatalf("Create cli: %v", err)
	}
	if _, err := router.Prompt(ctx, "run-1", idACP, "hi acp"); err != nil {
		t.Fatalf("Prompt acp: %v", err)
	}
	if _, err := router.Prompt(ctx, "run-1", idCLI, "hi cli"); err != nil {
		t.Fatalf("Prompt cli: %v", err)
	}

	if len(acpSess.byID) != 1 || len(cliSess.byID) != 1 || len(ocSess.byID) != 0 {
		t.Fatalf("wrong routing counts: acp=%d cli=%d oc=%d", len(acpSess.byID), len(cliSess.byID), len(ocSess.byID))
	}
	if err := router.NotifyRunCompleted(ctx, "run-1"); err != nil {
		t.Fatalf("NotifyRunCompleted: %v", err)
	}
	if len(acpSup.stopped) != 1 || len(ocSup.stopped) != 1 {
		t.Fatalf("want both backends stopped, got acp=%v oc=%v", acpSup.stopped, ocSup.stopped)
	}
}

func TestLocalPoolSemaphore_EnforcesBoundAndIdempotency(t *testing.T) {
	sem := NewLocalPoolSemaphoreWithReserve(3, 1) // effective limit = 2
	if sem.Limit() != 2 {
		t.Fatalf("limit=%d, want 2", sem.Limit())
	}
	if err := sem.Acquire("w1"); err != nil {
		t.Fatalf("Acquire w1: %v", err)
	}
	if err := sem.Acquire("w1"); err != nil {
		t.Fatalf("idempotent Acquire w1: %v", err)
	}
	if err := sem.Acquire("w2"); err != nil {
		t.Fatalf("Acquire w2: %v", err)
	}
	if err := sem.Acquire("w3"); !errors.Is(err, swarm.ErrLocalPoolFull) {
		t.Fatalf("Acquire w3 want ErrLocalPoolFull, got %v", err)
	}
	sem.Release("w1")
	sem.Release("w1") // idempotent no-op
	if sem.Active() != 1 {
		t.Fatalf("active=%d, want 1", sem.Active())
	}
	if err := sem.Acquire("w3"); err != nil {
		t.Fatalf("Acquire w3 after release: %v", err)
	}
}

type routerFakeProv struct {
	mu      sync.Mutex
	failID  string
	dirs    map[string]string
	release int
}

func newRouterFakeProv() *routerFakeProv { return &routerFakeProv{dirs: make(map[string]string)} }

func (p *routerFakeProv) Provision(_ context.Context, workerID, _ string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failID == workerID {
		return "", errors.New("worktree failed")
	}
	dir := "/tmp/" + workerID
	p.dirs[workerID] = dir
	return dir, nil
}

func (p *routerFakeProv) Release(_ context.Context, workerID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.release++
	delete(p.dirs, workerID)
	return nil
}

type memEmitter struct {
	mu     sync.Mutex
	events []swarm.SwarmEvent
}

func (e *memEmitter) Emit(_ context.Context, ev swarm.SwarmEvent) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, ev)
	return nil
}

func (e *memEmitter) Subscribe(_ swarm.WorkerID) (<-chan swarm.SwarmEvent, func()) {
	ch := make(chan swarm.SwarmEvent)
	return ch, func() { close(ch) }
}

func (e *memEmitter) Close() {}

func (e *memEmitter) countKind(workerID string, kind swarm.EventKind) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, ev := range e.events {
		if ev.WorkerID.String() == workerID && ev.Kind == kind {
			n++
		}
	}
	return n
}

func TestSwarmService_LocalSemaphoreRejectsThirdAndAllowsCloud(t *testing.T) {
	ctx := context.Background()
	prov := newRouterFakeProv()
	em := &memEmitter{}
	router := NewRuntimeRouter(swarm.RuntimeOpenCode)
	ocSup := &stubSupervisor{}
	ocSess := newFakeSessions()
	router.RegisterDriver(RuntimeDriver{Kind: swarm.RuntimeOpenCode, Supervisor: ocSup, Sessions: ocSess})
	router.RegisterDriver(RuntimeDriver{Kind: swarm.RuntimeRemote, Sessions: newFakeSessions()})

	reg := NewWorkerRegistry(router)
	sem := NewLocalPoolSemaphore(2)
	svc := NewSwarmService(prov, em).
		WithBackendSupervisor(router).
		WithRuntimeRouter(router).
		WithLocalSemaphore(sem).
		WithWorkerSessions(ctx, router, reg, 5*time.Second)

	if err := svc.StartWorkerWith(ctx, "w1", "b1", "r1", StartOptions{ProviderID: "magnitude"}); err != nil {
		t.Fatalf("start w1: %v", err)
	}
	if err := svc.StartWorkerWith(ctx, "w2", "b2", "r1", StartOptions{ProviderID: "ollama"}); err != nil {
		t.Fatalf("start w2: %v", err)
	}
	if err := svc.StartWorkerWith(ctx, "w3", "b3", "r1", StartOptions{ProviderID: "magnitude"}); !errors.Is(err, swarm.ErrLocalPoolFull) {
		t.Fatalf("w3 want ErrLocalPoolFull, got %v", err)
	}
	// Cloud remote worker must still proceed when local pool is full.
	if err := svc.StartWorkerWith(ctx, "w-cloud", "bc", "r1", StartOptions{Runtime: swarm.RuntimeRemote, Pool: swarm.PoolCloud}); err != nil {
		t.Fatalf("start w-cloud: %v", err)
	}
	if sem.Active() != 2 {
		t.Fatalf("active local=%d, want 2", sem.Active())
	}
	if err := svc.CompleteWorker(ctx, "w1", "r1", swarm.NewCardRef("CD-1")); err != nil {
		t.Fatalf("complete w1: %v", err)
	}
	if sem.Active() != 1 {
		t.Fatalf("active local after complete=%d, want 1", sem.Active())
	}
}
