// Package opencodeserve supervises `opencode serve` processes and talks to
// them over HTTP. One process is meant to be shared by every worker of a
// single swarm run (CD-OPENCODE-SERVER-SUPERVISOR / EP-SWARM-OPENCODE-BACKEND)
// — this package only manages the process + HTTP session lifecycle; wiring it
// to swarm.start/EventSwarmRunCompleted is CD-SWARM-OPENCODE-WIRING.
//
// Design facts below are from real testing against the `opencode` CLI
// (2026-07-31), not assumed from --help text:
//   - `--port 0` is NOT an OS-assigned ephemeral port (unlike Go's
//     net.Listen(":0")) — it falls back to opencode's own fixed default
//     (4096), which would collide across concurrent runs. This package
//     allocates its own free port before launching the process and passes it
//     explicitly via --port.
//   - Basic Auth works exactly as documented: OPENCODE_SERVER_PASSWORD set →
//     unauthenticated or wrong-password requests get 401; correct
//     user "opencode" + that password get through.
package opencodeserve

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"strconv"
	"sync"
	"time"
)

// allocatePort asks the OS for a free ephemeral TCP port on loopback and
// immediately releases it. Same TOCTOU caveat as any "find a free port"
// helper (CD-A2A-PORT-ALLOCATOR's OSPortAllocator): another process could
// claim it before opencode serve binds it — waitForReady's authenticated
// HTTP probe (not just a TCP dial) at least makes a lost race detectable
// rather than silently talking to a stranger's server.
func allocatePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("opencodeserve: allocate port: %w", err)
	}
	defer l.Close()
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("opencodeserve: allocate port: unexpected listener address type %T", l.Addr())
	}
	return addr.Port, nil
}

// generatePassword returns a fresh random 32-byte hex-encoded secret, unique
// per server instance — never the same value shared across runs.
func generatePassword() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("opencodeserve: generate password: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// runSlot is the single reservation+result record for one runID's server,
// shared by every caller racing to start or reuse it. Exactly one goroutine
// (whichever creates the slot and stores it in Supervisor.servers) ever
// writes port/password/proc/err; every other caller only reads them, and
// only after observing done closed — the channel close/receive pair is what
// makes those unsynchronized reads safe (Go memory model: close happens
// before the corresponding receive returns), so no separate mutex is needed
// for the slot's own fields once done is closed.
type runSlot struct {
	done chan struct{}

	// Set exactly once, by the launching goroutine, strictly before done is
	// closed. ready is true only when port/password/proc are valid; err is
	// set only on failure (including "stopped while starting").
	ready    bool
	port     int
	password string
	version  string
	proc     processHandle
	err      error
}

func isExited(proc processHandle) bool {
	select {
	case <-proc.Exited():
		return true
	default:
		return false
	}
}

// Supervisor manages `opencode serve` processes, one per swarm runID.
type Supervisor struct {
	binary  string
	workDir string
	runner  commandRunner

	mu      sync.Mutex
	servers map[string]*runSlot

	readinessAttempts int
	readinessInterval time.Duration
	readVersion       versionReader
}

// NewSupervisor constructs a Supervisor that launches `opencode serve`
// rooted at workDir. binary defaults to "opencode" when empty.
func NewSupervisor(binary, workDir string) *Supervisor {
	if binary == "" {
		binary = "opencode"
	}
	return &Supervisor{
		binary:            binary,
		workDir:           workDir,
		runner:            execCommandRunner{},
		servers:           make(map[string]*runSlot),
		readinessAttempts: 50,
		readinessInterval: 100 * time.Millisecond,
		readVersion:       readServerVersion,
	}
}

// newSupervisorForTest injects a fake commandRunner, bypassing the real
// `opencode` binary entirely — used by supervisor_test.go. No readiness
// delay: the fake's server (if any) is ready immediately, so polling can't help.
func newSupervisorForTest(runner commandRunner) *Supervisor {
	return &Supervisor{
		binary:            "opencode",
		workDir:           ".",
		runner:            runner,
		servers:           make(map[string]*runSlot),
		readinessAttempts: 1,
		readinessInterval: 0,
		readVersion:       func(context.Context, string) (string, error) { return "opencode vTEST", nil },
	}
}

// ErrRunAlreadyStarted is returned by StartServer when runID already has a
// server running (or currently starting) — never silently replaced, since
// that would orphan the first process with no way to ever kill it.
var ErrRunAlreadyStarted = fmt.Errorf("opencodeserve: run already has a server started")

// StartServer launches a fresh `opencode serve` process for runID: allocates
// a free loopback port, generates a per-run random password, launches the
// process with a filtered environment, and waits for an authenticated HTTP
// request to succeed before returning. Returns the port and password the
// caller needs to construct a Client (or just call Client methods directly
// via the returned values). Calling StartServer twice for the same runID
// returns ErrRunAlreadyStarted rather than starting a second process — the
// caller must call StopServer first to replace it. Callers that want
// idempotent reuse instead of this error should call EnsureServer.
func (s *Supervisor) StartServer(ctx context.Context, runID string) (port int, password string, err error) {
	if runID == "" {
		return 0, "", fmt.Errorf("opencodeserve: runID is required")
	}

	s.mu.Lock()
	if _, exists := s.servers[runID]; exists {
		s.mu.Unlock()
		return 0, "", ErrRunAlreadyStarted
	}
	mySlot := &runSlot{done: make(chan struct{})}
	s.servers[runID] = mySlot
	s.mu.Unlock()

	return s.finishLaunch(ctx, runID, mySlot)
}

// finishLaunch runs the actual launch for a slot this goroutine just
// reserved, then reconciles the result against the map under lock — using
// pointer identity (cur == mySlot), not mere key existence, so a concurrent
// StopServer that removed (or a StartServer that replaced) this exact
// reservation while the slow launch was in flight is detected. If the
// reservation was stolen out from under a successful launch, the just-started
// process is killed rather than leaked or silently installed over whatever
// replaced it (the bug an earlier version of this method had: an
// unconditional `s.servers[runID] = handle` on success ignored who currently
// owned the slot).
func (s *Supervisor) finishLaunch(ctx context.Context, runID string, mySlot *runSlot) (port int, password string, err error) {
	port, password, version, proc, launchErr := s.launch(ctx, runID)

	s.mu.Lock()
	cur, exists := s.servers[runID]
	stillMine := exists && cur == mySlot
	if stillMine {
		if launchErr == nil {
			mySlot.ready = true
			mySlot.port = port
			mySlot.password = password
			mySlot.version = version
			mySlot.proc = proc
		} else {
			delete(s.servers, runID) // release the reservation so a later call can retry
		}
	}
	s.mu.Unlock()

	switch {
	case launchErr != nil:
		mySlot.err = launchErr
		close(mySlot.done)
		return 0, "", launchErr
	case !stillMine:
		_ = proc.Kill()
		stolenErr := fmt.Errorf("opencodeserve: run %q was stopped before its server finished starting", runID)
		mySlot.err = stolenErr
		close(mySlot.done)
		return 0, "", stolenErr
	default:
		close(mySlot.done)
		return port, password, nil
	}
}

// launch does the actual allocate+spawn+wait-for-ready work, isolated from
// StartServer's slot-reservation bookkeeping so error paths there stay simple.
func (s *Supervisor) launch(ctx context.Context, runID string) (int, string, string, processHandle, error) {
	version, err := s.readVersion(ctx, s.binary)
	if err != nil {
		return 0, "", "", nil, fmt.Errorf("opencodeserve: start server for run %q: %w", runID, err)
	}
	port, err := allocatePort()
	if err != nil {
		return 0, "", "", nil, err
	}
	password, err := generatePassword()
	if err != nil {
		return 0, "", "", nil, err
	}

	args := []string{"serve", "--port", strconv.Itoa(port), "--hostname", "127.0.0.1"}
	env := append(filterSensitiveEnv(os.Environ()), "OPENCODE_SERVER_PASSWORD="+password)
	proc, err := s.runner.Start(s.binary, args, s.workDir, env)
	if err != nil {
		return 0, "", "", nil, fmt.Errorf("opencodeserve: start server for run %q: %w", runID, err)
	}

	if err := s.waitForReady(ctx, port, password, version, proc); err != nil {
		_ = proc.Kill()
		return 0, "", "", nil, fmt.Errorf("opencodeserve: server for run %q never became ready: %w", runID, err)
	}
	return port, password, version, proc, nil
}

// waitForReady polls with a real authenticated request (Client.Ping)
// rather than a bare TCP dial — proving the listener is actually opencode
// serving with OUR password, not merely "something is listening on this
// port" (a TCP-only check cannot tell those apart if the port-allocation
// TOCTOU race is lost). Bails out immediately, with the process's stderr
// tail, if the process exits on its own before becoming ready — instead of
// spinning through the full attempt budget polling a corpse.
func (s *Supervisor) waitForReady(ctx context.Context, port int, password, version string, proc processHandle) error {
	client := NewClient(port, password, version)
	var lastErr error
	for attempt := 0; attempt < s.readinessAttempts; attempt++ {
		select {
		case <-proc.Exited():
			tail := proc.StderrTail()
			if tail != "" {
				return fmt.Errorf("process exited before becoming ready, stderr: %s", tail)
			}
			return fmt.Errorf("process exited before becoming ready (no stderr captured)")
		default:
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if pingErr := client.Ping(ctx); pingErr == nil {
			return nil
		} else {
			lastErr = pingErr
		}
		if attempt < s.readinessAttempts-1 {
			time.Sleep(s.readinessInterval)
		}
	}
	return fmt.Errorf("never answered an authenticated request: %w", lastErr)
}

// EnsureServer returns the port/password of runID's opencode serve process,
// starting one only if this is the first call for runID and reusing the
// existing process for every subsequent call — every worker of one swarm run
// shares a single opencode serve instance (EP-SWARM-OPENCODE-BACKEND,
// CD-SWARM-OPENCODE-WIRING). Concurrent first calls for the same brand-new
// runID: exactly one goroutine actually launches the process; every other
// caller waits on that SAME attempt's outcome and returns it directly
// (success or failure) rather than each retrying its own launch — an
// earlier version had every waiter re-attempt after observing a failure,
// turning one failing runID into as many launch attempts as there were
// concurrent callers (review finding: a thundering herd, and ~8x the
// intended readiness-poll latency under the production timing budget).
func (s *Supervisor) EnsureServer(ctx context.Context, runID string) (port int, password string, err error) {
	if runID == "" {
		return 0, "", fmt.Errorf("opencodeserve: runID is required")
	}

	for {
		s.mu.Lock()
		slot, exists := s.servers[runID]
		switch {
		case exists && slot.ready:
			if isExited(slot.proc) {
				// The reused process died without StopServer ever being
				// called — treat it as gone rather than handing back a dead
				// port/password, and let this call become the launcher of a
				// fresh one.
				delete(s.servers, runID)
				s.mu.Unlock()
				continue
			}
			port, password := slot.port, slot.password
			s.mu.Unlock()
			return port, password, nil

		case exists && !slot.ready:
			s.mu.Unlock()
			select {
			case <-slot.done:
			case <-ctx.Done():
				return 0, "", ctx.Err()
			}
			if slot.err != nil {
				return 0, "", slot.err
			}
			return slot.port, slot.password, nil

		default:
			mySlot := &runSlot{done: make(chan struct{})}
			s.servers[runID] = mySlot
			s.mu.Unlock()
			return s.finishLaunch(ctx, runID, mySlot)
		}
	}
}

// PID returns the OS process id of runID's running opencode serve process.
// ok is false when runID has no server (never started, already stopped, or
// still starting) — used only for durable observability records, never for
// process control.
func (s *Supervisor) PID(runID string) (pid int, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	slot, exists := s.servers[runID]
	if !exists || !slot.ready || slot.proc == nil {
		return 0, false
	}
	return slot.proc.PID(), true
}

// ActiveRun is one runID's live opencode serve process, for cross-session
// observability (CD-SWARM-RUN-OBSERVABILITY) — deliberately excludes the
// password, same rationale as swarm_run_servers (migration 0115): a live
// credential with no reason to leave the Supervisor's memory.
type ActiveRun struct {
	RunID string
	Port  int
	PID   int
}

// ActiveRuns returns every runID with a ready (fully started) server. A run
// whose launch is still in flight (not yet ready) is omitted — it isn't a
// server anyone can observe or tear down yet.
func (s *Supervisor) ActiveRuns() []ActiveRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ActiveRun, 0, len(s.servers))
	for runID, slot := range s.servers {
		if !slot.ready || slot.proc == nil || isExited(slot.proc) {
			continue
		}
		out = append(out, ActiveRun{RunID: runID, Port: slot.port, PID: slot.proc.PID()})
	}
	return out
}

// StopServer kills the `opencode serve` process for runID and forgets it.
// Idempotent — an unknown runID (never started, or already stopped) is a
// silent no-op, and so is a runID whose process already exited on its own
// (verified empirically: Kill() on an already-exited process returns "os:
// process already finished" — StopServer must not surface that as a
// caller-facing error, since from the caller's perspective there simply is
// no process left to stop, which is exactly the outcome it wanted). If a
// launch for runID is still in flight (slot not yet ready), there is no
// process here to kill YET — removing the slot is enough: finishLaunch's
// pointer-identity check (cur == mySlot) will detect the reservation is gone
// once its launch completes and kill the just-started process itself
// instead of installing it (see finishLaunch).
func (s *Supervisor) StopServer(runID string) error {
	s.mu.Lock()
	slot, ok := s.servers[runID]
	if ok {
		delete(s.servers, runID)
	}
	s.mu.Unlock()
	if !ok || !slot.ready || slot.proc == nil || isExited(slot.proc) {
		return nil
	}
	if err := slot.proc.Kill(); err != nil {
		return fmt.Errorf("opencodeserve: stop server for run %q: %w", runID, err)
	}
	return nil
}
