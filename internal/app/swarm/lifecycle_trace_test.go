package swarmapp

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// Trace tests mirroring spec/swarm_multi_runtime_lifecycle.spock:
// 1. Failed start rolls back local semaphore slot and allows immediate reuse.
// 2. Lost answer on Create reconciles orphaned sessions by tag and frees slot.
// 3. Concurrent CompleteWorker/FailWorker delivers exactly one terminal event.
// 4. Run server stops only after the run is sealed and the last worker ends.

func TestSwarmTrace_FailedStartRollsBackSlotForReuse(t *testing.T) {
	ctx := context.Background()
	prov := newRouterFakeProv()
	prov.failID = "w-fail"
	em := &memEmitter{}
	router := NewRuntimeRouter(swarm.RuntimeACP)
	sup := &stubSupervisor{}
	sess := newFakeSessions()
	router.RegisterDriver(RuntimeDriver{Kind: swarm.RuntimeACP, Supervisor: sup, Sessions: sess})

	reg := NewWorkerRegistry(router)
	sem := NewLocalPoolSemaphore(1)
	svc := NewSwarmService(prov, em).
		WithBackendSupervisor(router).
		WithRuntimeRouter(router).
		WithLocalSemaphore(sem).
		WithWorkerSessions(ctx, router, reg, 5*time.Second)

	if err := svc.StartWorkerWith(ctx, "w-fail", "b1", "r1", StartOptions{Runtime: swarm.RuntimeACP, Pool: swarm.PoolLocal}); err == nil {
		t.Fatal("expected provision failure")
	}
	if sem.Active() != 0 {
		t.Fatalf("leaked local slot: active=%d", sem.Active())
	}
	// Immediate reuse of the freed slot must succeed.
	if err := svc.StartWorkerWith(ctx, "w-ok", "b2", "r2", StartOptions{Runtime: swarm.RuntimeACP, Pool: swarm.PoolLocal}); err != nil {
		t.Fatalf("reuse after failed start: %v", err)
	}
	if sem.Active() != 1 {
		t.Fatalf("active=%d, want 1", sem.Active())
	}
	if err := svc.CompleteWorker(ctx, "w-ok", "r2", swarm.NewCardRef("CD-SWARM-08")); err != nil {
		t.Fatalf("complete w-ok: %v", err)
	}
	if sem.Active() != 0 {
		t.Fatalf("active after complete=%d, want 0", sem.Active())
	}
}

func TestSwarmTrace_LostAnswerReconcilesByTagAndReleasesSlot(t *testing.T) {
	ctx := context.Background()
	prov := newRouterFakeProv()
	em := &memEmitter{}
	router := NewRuntimeRouter(swarm.RuntimeACP)
	sup := &stubSupervisor{}
	sess := newFakeSessions()
	sess.createLost = true
	router.RegisterDriver(RuntimeDriver{Kind: swarm.RuntimeACP, Supervisor: sup, Sessions: sess})

	reg := NewWorkerRegistry(router)
	sem := NewLocalPoolSemaphore(1)
	svc := NewSwarmService(prov, em).
		WithBackendSupervisor(router).
		WithRuntimeRouter(router).
		WithLocalSemaphore(sem).
		WithWorkerSessions(ctx, router, reg, 5*time.Second)

	err := svc.StartWorkerWith(ctx, "w1", "b1", "r1", StartOptions{
		Runtime: swarm.RuntimeACP,
		Pool:    swarm.PoolLocal,
		Prompt:  "do work",
	})
	if !errors.Is(err, ErrSessionAnswerLost) {
		t.Fatalf("want ErrSessionAnswerLost, got %v", err)
	}
	if sem.Active() != 0 {
		t.Fatalf("local slot leaked after lost answer: active=%d", sem.Active())
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if s := sess.byID["ses_1"]; s == nil || !s.deleted || !s.aborted {
		t.Fatalf("expected orphaned session aborted & deleted, got %+v", s)
	}
}

func TestSwarmTrace_SingleTerminalEventAndDeferredServerStop(t *testing.T) {
	ctx := context.Background()
	prov := newRouterFakeProv()
	em := &memEmitter{}
	router := NewRuntimeRouter(swarm.RuntimeOpenCode)
	sup := &stubSupervisor{}
	sess := newFakeSessions()
	router.RegisterDriver(RuntimeDriver{Kind: swarm.RuntimeOpenCode, Supervisor: sup, Sessions: sess})

	proj := NewSwarmProjection()
	reg := NewWorkerRegistry(router)
	fin := NewRunFinisher(proj, reg)
	sem := NewLocalPoolSemaphore(2)
	tap := &traceTapEmitter{inner: em, proj: proj, finisher: fin}

	svc := NewSwarmService(prov, tap).
		WithBackendSupervisor(router).
		WithRuntimeRouter(router).
		WithLocalSemaphore(sem).
		WithWorkerSessions(ctx, router, reg, 5*time.Second)

	if err := svc.StartWorkerWith(ctx, "w1", "b1", "r1", StartOptions{Pool: swarm.PoolLocal}); err != nil {
		t.Fatalf("start w1: %v", err)
	}
	if err := svc.StartWorkerWith(ctx, "w2", "b2", "r1", StartOptions{Pool: swarm.PoolLocal}); err != nil {
		t.Fatalf("start w2: %v", err)
	}
	if _, err := fin.Seal(ctx, "r1"); err != nil {
		t.Fatalf("seal r1: %v", err)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = svc.CompleteWorker(ctx, "w1", "r1", swarm.NewCardRef("CD-1"))
	}()
	go func() {
		defer wg.Done()
		_ = svc.FailWorker(ctx, "w1", "r1", "race")
	}()
	wg.Wait()

	total := em.countKind("w1", swarm.EventWorkerCompleted) + em.countKind("w1", swarm.EventWorkerFailed)
	if total != 1 {
		t.Fatalf("w1 terminal events = %d, want exactly 1", total)
	}
	sup.mu.Lock()
	stoppedWhileActive := len(sup.stopped)
	sup.mu.Unlock()
	if stoppedWhileActive != 0 {
		t.Fatalf("server stopped while w2 still active: %v", sup.stopped)
	}
	if err := svc.CompleteWorker(ctx, "w2", "r1", swarm.NewCardRef("CD-2")); err != nil {
		t.Fatalf("complete w2: %v", err)
	}
	sup.mu.Lock()
	defer sup.mu.Unlock()
	if len(sup.stopped) != 1 {
		t.Fatalf("want server stopped once after last worker, got %v", sup.stopped)
	}
}

type traceTapEmitter struct {
	inner    swarm.SwarmEmitter
	proj     *SwarmProjection
	finisher *RunFinisher
}

func (t *traceTapEmitter) Emit(ctx context.Context, ev swarm.SwarmEvent) error {
	if err := t.inner.Emit(ctx, ev); err != nil {
		return err
	}
	t.proj.Apply(ev)
	if ev.Kind == swarm.EventWorkerCompleted || ev.Kind == swarm.EventWorkerFailed {
		_, _ = t.finisher.Check(ctx, ev.RunID)
	}
	return nil
}

func (t *traceTapEmitter) Subscribe(id swarm.WorkerID) (<-chan swarm.SwarmEvent, func()) {
	return t.inner.Subscribe(id)
}

func (t *traceTapEmitter) Close() { t.inner.Close() }
