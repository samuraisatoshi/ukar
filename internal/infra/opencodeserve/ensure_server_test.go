package opencodeserve

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

func TestSupervisor_EnsureServer_SecondCallReusesExistingProcess(t *testing.T) {
	runner := &listeningCommandRunner{}
	defer runner.close()
	s := newSupervisorForTest(runner)

	port1, pw1, err := s.EnsureServer(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("first EnsureServer: %v", err)
	}
	port2, pw2, err := s.EnsureServer(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("second EnsureServer: %v", err)
	}
	if port1 != port2 || pw1 != pw2 {
		t.Errorf("EnsureServer: second call for the same runID got a different server (port %d/%d, password %q/%q) — want the same process reused", port1, port2, pw1, pw2)
	}
	if got := runner.calls(); got != 1 {
		t.Errorf("EnsureServer: want exactly 1 process launched for 2 calls on the same runID, got %d", got)
	}

	pid, ok := s.PID("run-1")
	if !ok {
		t.Fatal("PID: want ok=true for a running server")
	}
	if pid != runner.handle.pid {
		t.Errorf("PID: got %d, want %d", pid, runner.handle.pid)
	}
}

func TestSupervisor_EnsureServer_ConcurrentCallsForNewRunID_LaunchExactlyOneProcess(t *testing.T) {
	runner := &listeningCommandRunner{}
	defer runner.close()
	s := newSupervisorForTest(runner)

	const n = 8
	type result struct {
		port     int
		password string
		err      error
	}
	results := make(chan result, n)
	var start sync.WaitGroup
	start.Add(1)
	for i := 0; i < n; i++ {
		go func() {
			start.Wait()
			port, password, err := s.EnsureServer(context.Background(), "run-1")
			results <- result{port, password, err}
		}()
	}
	start.Done()

	first := <-results
	if first.err != nil {
		t.Fatalf("EnsureServer: %v", first.err)
	}
	for i := 1; i < n; i++ {
		r := <-results
		if r.err != nil {
			t.Fatalf("EnsureServer (concurrent caller %d): %v", i, r.err)
		}
		if r.port != first.port || r.password != first.password {
			t.Errorf("EnsureServer: concurrent caller %d got a different server (port %d/%d, password %q/%q) — every caller for the same new runID must observe the same one", i, r.port, first.port, r.password, first.password)
		}
	}
	if got := runner.calls(); got != 1 {
		t.Errorf("EnsureServer: %d concurrent callers for one new runID must launch exactly 1 process, got %d", n, got)
	}
}

// flakyThenListeningRunner fails its first Start call (simulating e.g. "port
// already in use" on the first attempt) and delegates every subsequent call
// to a real listeningCommandRunner, so a retry can actually succeed.
type flakyThenListeningRunner struct {
	listeningCommandRunner
	mu       sync.Mutex
	failLeft int
	attempts int
}

func (f *flakyThenListeningRunner) Start(name string, args []string, dir string, env []string) (processHandle, error) {
	f.mu.Lock()
	f.attempts++
	if f.failLeft > 0 {
		f.failLeft--
		f.mu.Unlock()
		return nil, errors.New("boom")
	}
	f.mu.Unlock()
	return f.listeningCommandRunner.Start(name, args, dir, env)
}

func (f *flakyThenListeningRunner) attemptCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.attempts
}

// A reused server whose process has already exited (crashed, killed out of
// band) must not hand back its stale port/password — EnsureServer must
// notice and launch a fresh one instead.
func TestSupervisor_EnsureServer_DeadReusedProcess_LaunchesFreshOne(t *testing.T) {
	runner := &listeningCommandRunner{}
	defer runner.close()
	s := newSupervisorForTest(runner)

	port1, pw1, err := s.EnsureServer(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("first EnsureServer: %v", err)
	}
	runner.handle.exitNow("simulated crash")

	port2, pw2, err := s.EnsureServer(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("second EnsureServer (after crash): %v", err)
	}
	if port1 == port2 && pw1 == pw2 {
		t.Error("EnsureServer: reused a dead process's port/password instead of launching a fresh one")
	}
	if got := runner.calls(); got != 2 {
		t.Errorf("EnsureServer: want a fresh launch after the reused process died, got %d total launches", got)
	}
}

func TestSupervisor_EnsureServer_LaunchFailure_ReleasesReservationForRetry(t *testing.T) {
	runner := &flakyThenListeningRunner{failLeft: 1}
	defer runner.close()
	s := newSupervisorForTest(runner)

	if _, _, err := s.EnsureServer(context.Background(), "run-1"); err == nil {
		t.Fatal("EnsureServer: want error when the underlying command fails to start")
	}

	// The failed reservation must not permanently wedge run-1: a retry must
	// be allowed to actually launch, not be told the run is "already
	// started".
	if _, _, err := s.EnsureServer(context.Background(), "run-1"); err != nil {
		t.Fatalf("EnsureServer retry after failed launch: %v", err)
	}
	if got := runner.attemptCount(); got != 2 {
		t.Errorf("EnsureServer: want 2 launch attempts (failed + retried), got %d", got)
	}
}

// blockingCommandRunner blocks inside Start until unblock is closed, letting
// a test deterministically observe a launch "in flight" before it completes.
type blockingCommandRunner struct {
	listeningCommandRunner
	unblock chan struct{}
}

func (f *blockingCommandRunner) Start(name string, args []string, dir string, env []string) (processHandle, error) {
	<-f.unblock
	return f.listeningCommandRunner.Start(name, args, dir, env)
}

// Core race this session's redesign fixes: StopServer racing a still-in-flight
// EnsureServer launch for the SAME runID must not let the launch silently
// install (and thus leak) a process for a run that was already torn down —
// the earlier `s.servers[runID] = handle` (unconditional) would do exactly
// that. The fix must detect the stolen reservation and kill its own process.
func TestSupervisor_EnsureServer_StopServerDuringInFlightLaunch_KillsInsteadOfLeaking(t *testing.T) {
	runner := &blockingCommandRunner{unblock: make(chan struct{})}
	defer runner.close()
	s := newSupervisorForTest(runner)

	type ensureResult struct {
		port int
		err  error
	}
	resultCh := make(chan ensureResult, 1)
	go func() {
		port, _, err := s.EnsureServer(context.Background(), "run-1")
		resultCh <- ensureResult{port, err}
	}()

	// Give EnsureServer time to reserve the slot and block inside Start —
	// the reservation happens before Start is ever called, so by the time
	// the goroutine is scheduled and blocked here, run-1 is reserved.
	time.Sleep(20 * time.Millisecond)

	if err := s.StopServer("run-1"); err != nil {
		t.Fatalf("StopServer (during in-flight launch): %v", err)
	}

	close(runner.unblock) // let the stolen launch finish

	select {
	case res := <-resultCh:
		if res.err == nil {
			t.Fatal("EnsureServer: want an error when its reservation was stopped mid-launch, got nil")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("EnsureServer goroutine did not return within 2s")
	}

	if runner.handle == nil {
		t.Fatal("no process handle was ever created")
	}
	if runner.handle.killCount != 1 {
		t.Errorf("the stolen launch's process must be killed exactly once, got killCount=%d — an unkilled process here is a leak", runner.handle.killCount)
	}
	if _, ok := s.PID("run-1"); ok {
		t.Error("PID: want no server tracked for run-1 — the stolen launch must not install itself after StopServer already ran")
	}
}

// osProcessHandle.PID() had no coverage (the fake never exercises it) — this
// spawns a real short-lived process to prove it returns the actual OS pid,
// not a fake/hardcoded value.
func TestExecCommandRunner_PID_ReturnsRealProcessID(t *testing.T) {
	proc, err := execCommandRunner{}.Start("sleep", []string{"0.2"}, ".", os.Environ())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer proc.Kill()

	if pid := proc.PID(); pid <= 0 {
		t.Errorf("PID: got %d, want a positive OS process id", pid)
	}

	select {
	case <-proc.Exited():
	case <-time.After(2 * time.Second):
		t.Fatal("process did not exit within 2s")
	}
}
