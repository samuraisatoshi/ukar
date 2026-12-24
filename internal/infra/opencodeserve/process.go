package opencodeserve

import (
	"bytes"
	"os/exec"
	"regexp"
	"strings"
	"sync"

	"github.com/samuraisatoshi/ukar/internal/security"
)

// commandRunner starts an external command and returns a handle to it.
// Defined as an interface (not a bare exec.Command call inline in Supervisor)
// so tests can inject a fake instead of shelling out to the real `opencode`
// binary — mirrors the pattern used by CD-A2A-PROCESS-SUPERVISOR.
type commandRunner interface {
	Start(name string, args []string, dir string, env []string) (processHandle, error)
}

// processHandle is the minimal surface Supervisor needs from a started
// process: termination, whether it has already exited on its own, and a tail
// of its stderr for diagnostics — independent of *os.Process so tests can
// fake it.
type processHandle interface {
	Kill() error
	// Exited returns a channel that is closed when the process terminates on
	// its own (crash, early exit) — lets waitForReady bail out immediately
	// instead of polling a corpse for the full readiness budget.
	Exited() <-chan struct{}
	// StderrTail returns a bounded snapshot of the process's stderr, for
	// diagnosing a failed launch (e.g. "port already in use", missing auth
	// config) instead of a content-free "never became ready" error.
	StderrTail() string
	// PID returns the OS process id, for durable observability records
	// (CD-SWARM-OPENCODE-WIRING) — never used for process control, only
	// reporting.
	PID() int
}

type execCommandRunner struct{}

const maxStderrTail = 4096

// syncBuffer is a bytes.Buffer safe for concurrent write (from the process's
// stderr-copying goroutine, started internally by cmd.Start) and read (from
// StderrTail, called by whatever goroutine is diagnosing a failure).
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buf.Len() > maxStderrTail {
		b.buf.Reset()
	}
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type osProcessHandle struct {
	cmd    *exec.Cmd
	stderr *syncBuffer
	exited chan struct{}
}

func (h *osProcessHandle) Kill() error {
	if h.cmd.Process == nil {
		return nil
	}
	return h.cmd.Process.Kill()
}

func (h *osProcessHandle) Exited() <-chan struct{} { return h.exited }
func (h *osProcessHandle) StderrTail() string      { return h.stderr.String() }

func (h *osProcessHandle) PID() int {
	if h.cmd.Process == nil {
		return 0
	}
	return h.cmd.Process.Pid
}

// Start launches name with args, deliberately WITHOUT binding the process's
// lifetime to any context — this is a long-running daemon meant to outlive
// the call that starts it (e.g. an HTTP request handler), not a short-lived
// command awaited via exec.CommandContext (a mistake caught in review: an
// earlier version used CommandContext here, which SIGKILLs the child the
// instant the caller's request context is cancelled — confirmed empirically,
// the server died within ~400ms of the handler returning). Lifetime is owned
// exclusively by Supervisor.StopServer.
func (execCommandRunner) Start(name string, args []string, dir string, env []string) (processHandle, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = env
	stderr := &syncBuffer{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait() // reap; avoid a zombie process
		close(exited)
	}()
	return &osProcessHandle{cmd: cmd, stderr: stderr, exited: exited}, nil
}

// sensitiveEnvKeyRE matches env var key SUFFIXES not already covered by
// security.IsSecretKey's keyword list (e.g. UKAR_PG_DSN, UKAR_ADO_PAT) —
// anchored to end-of-string so it does NOT match PATH (which contains "pat"
// as a substring but must reach the child process unfiltered, or it can't
// find the opencode binary itself).
var sensitiveEnvKeyRE = regexp.MustCompile(`(?i)(_DSN|_PAT)$`)

// filterSensitiveEnv strips env vars whose key looks like it carries
// credential material before it reaches a spawned opencode serve process —
// combines the shared internal/security.IsSecretKey keyword list (password,
// secret, token, api_key, credential, auth, access_key, ...) with the
// DSN/PAT suffix check above, which IsSecretKey does not cover.
func filterSensitiveEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		key, _, ok := strings.Cut(e, "=")
		if ok && (security.IsSecretKey(key) || sensitiveEnvKeyRE.MatchString(key)) {
			continue
		}
		out = append(out, e)
	}
	return out
}
