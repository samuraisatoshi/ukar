package opencodeserve

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"testing"
)

// fakeProcessHandle records Kill calls and lets tests simulate the process
// exiting on its own (via exitNow) — needed to exercise waitForReady's
// early-bailout path (finding: don't poll a corpse for the full budget).
type fakeProcessHandle struct {
	killCount int
	killErr   error
	exited    chan struct{}
	stderr    string
	pid       int
}

// fakePID is a recognizable non-zero PID every fakeProcessHandle carries, so
// PID()-returning assertions can't tautologically pass against a zero value.
const fakePID = 4242

func newFakeProcessHandle() *fakeProcessHandle {
	return &fakeProcessHandle{exited: make(chan struct{}), pid: fakePID}
}

func (h *fakeProcessHandle) Kill() error {
	h.killCount++
	return h.killErr
}
func (h *fakeProcessHandle) Exited() <-chan struct{} { return h.exited }
func (h *fakeProcessHandle) StderrTail() string      { return h.stderr }
func (h *fakeProcessHandle) PID() int                { return h.pid }
func (h *fakeProcessHandle) exitNow(stderr string)   { h.stderr = stderr; close(h.exited) }

// fakeCommandRunner scripts Start's behavior for tests that don't need a
// real listening port (e.g. command-failure and never-ready paths).
type fakeCommandRunner struct {
	mu         sync.Mutex
	startErr   error
	startCount int
	lastArgs   []string
	lastEnv    []string
	handle     *fakeProcessHandle
}

func (f *fakeCommandRunner) Start(_ string, args []string, _ string, env []string) (processHandle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startCount++
	f.lastArgs = args
	f.lastEnv = env
	if f.startErr != nil {
		return nil, f.startErr
	}
	f.handle = newFakeProcessHandle()
	return f.handle, nil
}

func (f *fakeCommandRunner) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.startCount
}

// portFromArgs extracts the --port value the Supervisor generated, so the
// test can bind a listener on the SAME port before Start returns control to
// the Supervisor's readiness poll.
func portFromArgs(args []string) string {
	for i, a := range args {
		if a == "--port" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// listeningCommandRunner wraps fakeCommandRunner and additionally runs a
// real, minimal HTTP server on the port the Supervisor allocated, answering
// exactly what a real `opencode serve` v2.3 would to the readiness probe
// (an authenticated GET /api/session) — so waitForReady's real Client.Ping
// call succeeds deterministically without depending on the actual `opencode`
// binary being installed.
type listeningCommandRunner struct {
	fakeCommandRunner
	listenerMu sync.Mutex
	listener   net.Listener
}

func (f *listeningCommandRunner) Start(name string, args []string, dir string, env []string) (processHandle, error) {
	h, err := f.fakeCommandRunner.Start(name, args, dir, env)
	if err != nil {
		return nil, err
	}
	port := portFromArgs(args)
	password := passwordFromEnv(env)
	l, listenErr := net.Listen("tcp", "127.0.0.1:"+port)
	if listenErr != nil {
		return nil, listenErr
	}
	f.listenerMu.Lock()
	f.listener = l
	f.listenerMu.Unlock()
	go serveFakeReadiness(l, password)
	return h, nil
}

func (f *listeningCommandRunner) close() {
	f.listenerMu.Lock()
	l := f.listener
	f.listenerMu.Unlock()
	if l != nil {
		_ = l.Close()
	}
}

func passwordFromEnv(env []string) string {
	const prefix = "OPENCODE_SERVER_PASSWORD="
	for _, e := range env {
		if len(e) > len(prefix) && e[:len(prefix)] == prefix {
			return e[len(prefix):]
		}
	}
	return ""
}

// serveFakeReadiness answers GET /api/session like opencode v2.3 does for an
// authenticated caller: an empty session list. Any other path gets the web
// page (200 text/html), as the real server does. Runs until the listener closes.
func serveFakeReadiness(l net.Listener, password string) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/session", func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != basicAuthUser || pass != password {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[],"cursor":{"previous":null,"next":null}}`))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<!doctype html><html></html>"))
	})
	_ = http.Serve(l, mux)
}

func TestSupervisor_StartServer_AllocatesPortGeneratesPasswordAndBecomesReady(t *testing.T) {
	runner := &listeningCommandRunner{}
	defer runner.close()
	s := newSupervisorForTest(runner)

	port, password, err := s.StartServer(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	if port == 0 {
		t.Error("StartServer: want a non-zero allocated port")
	}
	if password == "" {
		t.Error("StartServer: want a non-empty generated password")
	}
	if got := portFromArgs(runner.lastArgs); got == "" {
		t.Error("StartServer: --port not passed to the launched command")
	}
	foundPassword := false
	for _, e := range runner.lastEnv {
		if e == "OPENCODE_SERVER_PASSWORD="+password {
			foundPassword = true
		}
	}
	if !foundPassword {
		t.Errorf("StartServer: OPENCODE_SERVER_PASSWORD=%s not found in env: %v", password, runner.lastEnv)
	}
}

func TestSupervisor_StartServer_TwoRunsGetDifferentPortsAndPasswords(t *testing.T) {
	runner1 := &listeningCommandRunner{}
	defer runner1.close()
	s1 := newSupervisorForTest(runner1)
	port1, pw1, err := s1.StartServer(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("StartServer run-1: %v", err)
	}

	runner2 := &listeningCommandRunner{}
	defer runner2.close()
	s2 := newSupervisorForTest(runner2)
	port2, pw2, err := s2.StartServer(context.Background(), "run-2")
	if err != nil {
		t.Fatalf("StartServer run-2: %v", err)
	}

	if port1 == port2 {
		t.Errorf("two independent StartServer calls got the same port %d — port allocation is not actually random/isolated", port1)
	}
	if pw1 == pw2 {
		t.Error("two independent StartServer calls got the same password — generatePassword is not producing unique values")
	}
}

func TestSupervisor_StartServer_RejectsEmptyRunID(t *testing.T) {
	runner := &listeningCommandRunner{}
	defer runner.close()
	s := newSupervisorForTest(runner)

	if _, _, err := s.StartServer(context.Background(), ""); err == nil {
		t.Fatal("StartServer: want error for empty runID")
	}
}

// Core race this card fixes: a second StartServer for a runID already
// running must NOT silently orphan the first process.
func TestSupervisor_StartServer_DuplicateRunID_RejectedNotOrphaned(t *testing.T) {
	runner := &listeningCommandRunner{}
	defer runner.close()
	s := newSupervisorForTest(runner)

	if _, _, err := s.StartServer(context.Background(), "run-1"); err != nil {
		t.Fatalf("first StartServer: %v", err)
	}
	firstHandle := runner.handle

	_, _, err := s.StartServer(context.Background(), "run-1")
	if !errors.Is(err, ErrRunAlreadyStarted) {
		t.Fatalf("second StartServer(run-1): got err %v, want ErrRunAlreadyStarted", err)
	}

	// The first process must still be tracked and killable — not silently
	// replaced/lost.
	if err := s.StopServer("run-1"); err != nil {
		t.Fatalf("StopServer: %v", err)
	}
	if firstHandle.killCount != 1 {
		t.Errorf("StopServer: want the FIRST process killed exactly once, got killCount=%d", firstHandle.killCount)
	}
}

func TestSupervisor_StartServer_NeverBecomesReady_KillsProcessAndErrors(t *testing.T) {
	// This fake starts the process but never listens on the port — readiness
	// polling must time out (or bail early via Exited), and the orphaned
	// process must be killed either way.
	runner := &fakeCommandRunner{}
	s := newSupervisorForTest(runner)

	_, _, err := s.StartServer(context.Background(), "run-1")
	if err == nil {
		t.Fatal("StartServer: want error when the port never becomes ready")
	}
	if runner.handle == nil || runner.handle.killCount != 1 {
		t.Error("StartServer: want the orphaned process killed exactly once after a readiness failure")
	}
}

func TestSupervisor_StartServer_ProcessExitsEarly_BailsOutWithStderr(t *testing.T) {
	runner := &fakeCommandRunner{}

	// Simulate the process crashing immediately, before the Supervisor even
	// gets to poll — the fake's Start doesn't know to do this on its own, so
	// this test exercises it by pre-closing exited via a wrapper.
	handle := newFakeProcessHandle()
	handle.exitNow("panic: address already in use")
	runner.handle = handle
	wrapped := &preExitedRunner{inner: runner, handle: handle}
	s2 := newSupervisorForTest(wrapped)

	_, _, err := s2.StartServer(context.Background(), "run-1")
	if err == nil {
		t.Fatal("StartServer: want error when the process exits before becoming ready")
	}
	if got := err.Error(); !contains(got, "address already in use") {
		t.Errorf("StartServer error = %q, want it to include the captured stderr tail", got)
	}
}

// preExitedRunner returns a handle that has already exited, regardless of
// what the wrapped runner would have produced.
type preExitedRunner struct {
	inner  commandRunner
	handle processHandle
}

func (r *preExitedRunner) Start(name string, args []string, dir string, env []string) (processHandle, error) {
	if _, err := r.inner.Start(name, args, dir, env); err != nil {
		return nil, err
	}
	return r.handle, nil
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (func() bool {
		for i := 0; i+len(substr) <= len(s); i++ {
			if s[i:i+len(substr)] == substr {
				return true
			}
		}
		return false
	})()
}

func TestSupervisor_StartServer_CommandFailure_Errors(t *testing.T) {
	runner := &fakeCommandRunner{startErr: errors.New("boom")}
	s := newSupervisorForTest(runner)

	if _, _, err := s.StartServer(context.Background(), "run-1"); err == nil {
		t.Fatal("StartServer: want error when the underlying command fails to start")
	}
}

func TestSupervisor_StopServer_KillsProcess(t *testing.T) {
	runner := &listeningCommandRunner{}
	defer runner.close()
	s := newSupervisorForTest(runner)

	if _, _, err := s.StartServer(context.Background(), "run-1"); err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	if err := s.StopServer("run-1"); err != nil {
		t.Fatalf("StopServer: %v", err)
	}
	if runner.handle.killCount != 1 {
		t.Errorf("StopServer: want the process Kill()ed exactly once, got %d", runner.handle.killCount)
	}
}

func TestSupervisor_StopServer_UnknownRunID_NoError(t *testing.T) {
	s := newSupervisorForTest(&fakeCommandRunner{})
	if err := s.StopServer("never-started"); err != nil {
		t.Errorf("StopServer on unknown runID: want nil, got %v", err)
	}
}

func TestSupervisor_StopServer_Idempotent(t *testing.T) {
	runner := &listeningCommandRunner{}
	defer runner.close()
	s := newSupervisorForTest(runner)

	if _, _, err := s.StartServer(context.Background(), "run-1"); err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	if err := s.StopServer("run-1"); err != nil {
		t.Fatalf("first StopServer: %v", err)
	}
	if err := s.StopServer("run-1"); err != nil {
		t.Fatalf("second StopServer: %v", err)
	}
	if runner.handle.killCount != 1 {
		t.Errorf("StopServer: want exactly 1 real Kill() call across both StopServer calls, got %d", runner.handle.killCount)
	}
}

func TestSupervisor_ActiveRuns_ListsReadyServersOnly(t *testing.T) {
	runner1 := &listeningCommandRunner{}
	defer runner1.close()
	s := newSupervisorForTest(runner1)

	if _, _, err := s.StartServer(context.Background(), "run-1"); err != nil {
		t.Fatalf("StartServer run-1: %v", err)
	}

	runs := s.ActiveRuns()
	if len(runs) != 1 {
		t.Fatalf("ActiveRuns: got %d runs, want 1: %+v", len(runs), runs)
	}
	got := runs[0]
	if got.RunID != "run-1" || got.Port == 0 || got.PID != runner1.handle.pid {
		t.Errorf("ActiveRuns: got %+v, want RunID=run-1 Port!=0 PID=%d", got, runner1.handle.pid)
	}

	if err := s.StopServer("run-1"); err != nil {
		t.Fatalf("StopServer: %v", err)
	}
	if runs := s.ActiveRuns(); len(runs) != 0 {
		t.Errorf("ActiveRuns after StopServer: got %+v, want empty", runs)
	}
}

// A server whose process exited on its own (crash) — without anyone ever
// calling StopServer — must not be reported as an active run.
func TestSupervisor_ActiveRuns_ExcludesExitedProcess(t *testing.T) {
	runner := &listeningCommandRunner{}
	defer runner.close()
	s := newSupervisorForTest(runner)

	if _, _, err := s.StartServer(context.Background(), "run-1"); err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	runner.handle.exitNow("simulated crash")

	if runs := s.ActiveRuns(); len(runs) != 0 {
		t.Errorf("ActiveRuns: got %+v, want empty — the process already exited", runs)
	}
}

// Kill() on an already-exited process returns an error ("os: process already
// finished") — StopServer must swallow that, not surface it, since from the
// caller's perspective there is simply no process left to stop.
func TestSupervisor_StopServer_ProcessAlreadyExitedOnItsOwn_NoError(t *testing.T) {
	runner := &listeningCommandRunner{}
	defer runner.close()
	s := newSupervisorForTest(runner)

	if _, _, err := s.StartServer(context.Background(), "run-1"); err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	runner.handle.exitNow("simulated crash")

	if err := s.StopServer("run-1"); err != nil {
		t.Errorf("StopServer on an already-exited process: want nil, got %v", err)
	}
}

func TestFilterSensitiveEnv_OpenCodeServe(t *testing.T) {
	in := []string{
		"UKAR_PG_DSN=postgres://user:pass@host/db",
		"UKAR_AGENT_TOKEN=shh",
		"AZURE_PAT=shh2",
		"ANTHROPIC_API_KEY=shh3",
		"PATH=/usr/bin",
		"HOME=/home/user",
	}
	out := filterSensitiveEnv(in)
	want := map[string]bool{"PATH=/usr/bin": true, "HOME=/home/user": true}
	if len(out) != len(want) {
		t.Fatalf("filterSensitiveEnv: got %v, want exactly %v", out, want)
	}
	for _, e := range out {
		if !want[e] {
			t.Errorf("filterSensitiveEnv: unexpected entry survived filtering: %q", e)
		}
	}
}

func TestFilterSensitiveEnv_PathIsNeverFiltered(t *testing.T) {
	// Regression guard: a naive substring match on "pat" would strip PATH
	// (contains "pat"), breaking the spawned process's ability to find its
	// own dependencies.
	out := filterSensitiveEnv([]string{"PATH=/usr/bin:/opt/homebrew/bin"})
	if len(out) != 1 {
		t.Fatalf("filterSensitiveEnv: PATH was incorrectly filtered: %v", out)
	}
}
