package agentregistry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// commandRunner executes an external command rooted at a fixed working
// directory and returns its stdout only (stderr is discarded from the
// returned string — see execCommandRunner). Defined as an interface (not a
// bare exec.Command call inline in ClaudeAgentProcessSupervisor) so tests can
// inject a fake instead of shelling out to the real `claude` binary — mirrors
// the PortAllocator pattern (CD-A2A-PORT-ALLOCATOR).
type commandRunner interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
}

// execCommandRunner runs commands via os/exec, rooted at dir. stdout and
// stderr are captured separately (not CombinedOutput) — a single stderr line
// (CLI update notice, auth hint) would otherwise corrupt the JSON this
// package parses from stdout, the same reasoning as claudecli.Complete.
type execCommandRunner struct {
	dir string
}

func (r execCommandRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = r.dir
	cmd.Env = filterSensitiveEnv(os.Environ())
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return stdout.String(), fmt.Errorf("%s: %s", name, detail)
	}
	return stdout.String(), nil
}

// sensitiveEnvKeyRE matches env var keys that must never reach a spawned
// domain-agent process: DB credentials, control-plane tokens/secrets, and PATs.
// A spawned agent runs autonomously with real tool access — inheriting
// ukar-core's own control-plane credentials would let it authenticate as
// ukar-core itself, a lateral-movement risk the parent process never intended.
var sensitiveEnvKeyRE = regexp.MustCompile(`(?i)(TOKEN|SECRET|PASSWORD|_DSN$|_PAT$)`)

func filterSensitiveEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		key, _, ok := strings.Cut(e, "=")
		if ok && sensitiveEnvKeyRE.MatchString(key) {
			continue
		}
		out = append(out, e)
	}
	return out
}

var backgroundedRE = regexp.MustCompile(`backgrounded\s*·\s*(\S+)\s*·`)

// claudeAgentEntry mirrors one element of `claude agents --json`.
type claudeAgentEntry struct {
	PID       int    `json:"pid"`
	ID        string `json:"id"`
	CWD       string `json:"cwd"`
	Kind      string `json:"kind"`      // "background" (spawned) vs "interactive" (a human's own session)
	StartedAt int64  `json:"startedAt"` // epoch millis
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
	State     string `json:"state"`
	Status    string `json:"status"`
}

const kindBackground = "background"

// ClaudeAgentProcessSupervisor spawns domain agents as headless Claude Code
// background sessions (`claude --background`). The spawned session's own
// SessionStart hook (scripts/hooks/a2a-session.js) announces it into the A2A
// roster — no bespoke registration code is needed here.
//
// Design deviations from the original spec, all confirmed by testing the
// real CLI before writing this (CD-A2A-PROCESS-SUPERVISOR scope doc):
//  1. `--session-id` is ignored under `--bg` (the CLI assigns its own), so
//     Spawn returns the InstanceID rather than accepting one.
//  2. Liveness is NOT PID-based: `--background` sessions run over a shared
//     pre-warmed worker pool ("bg-spare"), so a raw PID is not a valid
//     per-instance liveness signal. `claude agents --json` (list presence)
//     and `claude stop <id>` are the real liveness/kill primitives.
//  3. port/token are not consumed: no HTTP endpoint is bound by a
//     `--background` process (A2A is via the DB-backed inbox/roster, not
//     HTTP-to-agent), and the per-instance token cannot be pre-derived since
//     the InstanceID does not exist until after spawn.
//
// IsAlive/Terminate/ListManaged all filter to Kind == "background": `claude
// agents --json` also lists the operator's own live interactive sessions
// (kind "interactive"), which must never be treated as a managed domain-agent
// instance — confirmed live: the real listing on this machine includes the
// author's own interactive session rooted at this repo.
type ClaudeAgentProcessSupervisor struct {
	binary  string
	workDir string
	runner  commandRunner

	mu       sync.Mutex
	sessions map[agentregistry.InstanceID]string // InstanceID -> claude's short id, cache only (Terminate re-resolves from the live listing)

	// spawnPollAttempts/spawnPollInterval bound the retry loop that closes
	// the TOCTOU window between `--background` returning and the session
	// appearing in `claude agents --json`. Overridden to 1/0 in tests.
	spawnPollAttempts int
	spawnPollInterval time.Duration
}

var _ AgentProcessSupervisor = (*ClaudeAgentProcessSupervisor)(nil)

// NewClaudeAgentProcessSupervisor constructs a supervisor that launches
// `claude --background` sessions rooted at workDir. binary defaults to
// "claude" when empty. workDir is set as BOTH the spawned process's cwd
// (cmd.Dir) and the filter used to scope `claude agents --json` results to
// this repo — the two must be the same value or correlation silently breaks.
func NewClaudeAgentProcessSupervisor(binary, workDir string) *ClaudeAgentProcessSupervisor {
	if binary == "" {
		binary = "claude"
	}
	return &ClaudeAgentProcessSupervisor{
		binary:            binary,
		workDir:           workDir,
		runner:            execCommandRunner{dir: workDir},
		sessions:          make(map[agentregistry.InstanceID]string),
		spawnPollAttempts: 5,
		spawnPollInterval: 100 * time.Millisecond,
	}
}

// newClaudeAgentProcessSupervisorForTest injects a fake runner, bypassing the
// real `claude` binary entirely — used by process_supervisor_test.go. No
// retry delay: the fake's response is static, so retrying can't help.
func newClaudeAgentProcessSupervisorForTest(workDir string, runner commandRunner) *ClaudeAgentProcessSupervisor {
	return &ClaudeAgentProcessSupervisor{
		binary:            "claude",
		workDir:           workDir,
		runner:            runner,
		sessions:          make(map[agentregistry.InstanceID]string),
		spawnPollAttempts: 1,
		spawnPollInterval: 0,
	}
}

// binaryAvailable reports whether s.binary can be resolved on PATH, without
// forking a process — used to fail fast (and quietly) when `claude` is
// simply not installed/reachable, rather than surfacing an exec error on
// every IsAlive call on a live status-check path (agent.status).
func (s *ClaudeAgentProcessSupervisor) binaryAvailable() bool {
	_, err := exec.LookPath(s.binary)
	return err == nil
}

// Spawn launches profile as a `claude --background` session and returns the
// InstanceID the CLI assigned it (see type doc, deviation 1). On any failure
// AFTER the process was actually launched (parse/correlate/validate errors),
// Spawn makes a best-effort attempt to stop the orphaned session before
// returning the error — an unreachable, untracked background session is
// worse than a slightly noisier error path.
func (s *ClaudeAgentProcessSupervisor) Spawn(ctx context.Context, profile agentregistry.AgentProfile) (agentregistry.InstanceID, error) {
	if err := profile.ID.Validate(); err != nil {
		return "", fmt.Errorf("agentregistry: spawn: %w", err)
	}

	args := []string{"--background", "--permission-mode", "acceptEdits", "-n", string(profile.ID)}
	if profile.SystemPrompt != "" {
		args = append(args, "--system-prompt", profile.SystemPrompt)
	}
	if profile.ModelPrimary != "" {
		args = append(args, "--model", profile.ModelPrimary)
	}
	args = append(args, fmt.Sprintf(
		"Você é o domain agent %q (papel %s). Aguarde instruções via A2A (agent_send/agent_broadcast).",
		profile.ID, profile.Role,
	))

	out, err := s.runner.Run(ctx, s.binary, args...)
	if err != nil {
		return "", fmt.Errorf("agentregistry: spawn %q: %w", profile.ID, err)
	}
	m := backgroundedRE.FindStringSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("agentregistry: spawn %q: could not parse background session id from output", profile.ID)
	}
	shortID := m[1]

	// The spawned session may not appear in `claude agents --json` the
	// instant --background returns (TOCTOU between launch and listing) — a
	// few short retries closes that window without a long fixed sleep.
	var entries []claudeAgentEntry
	for attempt := 0; attempt < s.spawnPollAttempts; attempt++ {
		entries, err = s.listEntries(ctx)
		if err != nil {
			s.bestEffortStop(ctx, shortID)
			return "", fmt.Errorf("agentregistry: spawn %q: %w", profile.ID, err)
		}
		if s.findEntry(entries, shortID) != nil {
			break
		}
		if attempt < s.spawnPollAttempts-1 {
			time.Sleep(s.spawnPollInterval)
		}
	}
	e := s.findEntry(entries, shortID)
	if e == nil {
		s.bestEffortStop(ctx, shortID)
		return "", fmt.Errorf("agentregistry: spawn %q: session %q not found in `claude agents --json` after spawn", profile.ID, shortID)
	}
	id := agentregistry.InstanceID(e.SessionID)
	if verr := id.Validate(); verr != nil {
		s.bestEffortStop(ctx, shortID)
		return "", fmt.Errorf("agentregistry: spawn %q: assigned session id %q is not a valid instance id: %w", profile.ID, e.SessionID, verr)
	}
	s.mu.Lock()
	s.sessions[id] = shortID
	s.mu.Unlock()
	return id, nil
}

// findEntry returns the background-kind entry matching shortID and s.workDir,
// or nil. Correlating by BOTH fields (not short id alone) avoids collisions
// with unrelated repos also running `claude --background` sessions system-wide.
func (s *ClaudeAgentProcessSupervisor) findEntry(entries []claudeAgentEntry, shortID string) *claudeAgentEntry {
	for i := range entries {
		e := &entries[i]
		if e.Kind == kindBackground && e.ID == shortID && e.CWD == s.workDir {
			return e
		}
	}
	return nil
}

// bestEffortStop attempts to clean up a just-launched, now-orphaned session.
// Errors are intentionally swallowed: this only runs on an already-failing
// path, and a cleanup failure must not mask the original error.
func (s *ClaudeAgentProcessSupervisor) bestEffortStop(ctx context.Context, shortID string) {
	if shortID == "" {
		return
	}
	_, _ = s.runner.Run(ctx, s.binary, "stop", shortID)
}

// IsAlive reports whether id has a live background-kind entry in
// `claude agents --json`. Degrades to (false, nil) — never an error — when
// the `claude` binary is not resolvable on PATH, since this sits on the live
// `agent.status` request path (via AgentSchedulerService.GetStatus) and an
// environment simply missing the CLI must not turn every status check into
// a 500.
func (s *ClaudeAgentProcessSupervisor) IsAlive(ctx context.Context, id agentregistry.InstanceID) (bool, error) {
	if !s.binaryAvailable() {
		return false, nil
	}
	entries, err := s.listEntries(ctx)
	if err != nil {
		return false, nil
	}
	for _, e := range entries {
		if e.Kind == kindBackground && e.SessionID == string(id) {
			return true, nil
		}
	}
	return false, nil
}

// Terminate stops the background session for id via `claude stop`. Resolves
// the short id from the LIVE listing (not only the in-process sessions
// cache) — the cache only ever holds ids this exact supervisor instance
// spawned, but Terminate must also be able to kill a session spawned before
// an ukar-core restart, or by a different mechanism entirely (the whole point
// of cross-session observability). Idempotent: an id absent from the live
// listing (never existed, or already stopped) is a silent no-op —
// HeartbeatService's stale-sweep calls this unconditionally for every
// DB-tracked instance, most of which were never spawned by any supervisor.
func (s *ClaudeAgentProcessSupervisor) Terminate(ctx context.Context, id agentregistry.InstanceID) error {
	entries, err := s.listEntries(ctx)
	if err != nil {
		return fmt.Errorf("agentregistry: terminate %s: %w", id, err)
	}
	var shortID string
	for _, e := range entries {
		if e.Kind == kindBackground && e.SessionID == string(id) {
			shortID = e.ID
			break
		}
	}
	if shortID == "" {
		return nil
	}
	if _, err := s.runner.Run(ctx, s.binary, "stop", shortID); err != nil {
		return fmt.Errorf("agentregistry: terminate %s: %w", id, err)
	}
	s.mu.Lock()
	delete(s.sessions, id)
	s.mu.Unlock()
	return nil
}

// ListManaged returns every `claude --background` session rooted at workDir,
// for cross-session observability (CD-A2A-PROCESS-SUPERVISOR) — any session
// can call this, not just the one that spawned an instance, since the
// supervisor lives in the single shared ukar-core process.
func (s *ClaudeAgentProcessSupervisor) ListManaged(ctx context.Context) ([]ManagedInstance, error) {
	entries, err := s.listEntries(ctx)
	if err != nil {
		return nil, fmt.Errorf("agentregistry: list managed: %w", err)
	}
	out := make([]ManagedInstance, 0, len(entries))
	for _, e := range entries {
		if e.Kind != kindBackground || e.CWD != s.workDir {
			continue
		}
		out = append(out, ManagedInstance{
			InstanceID: agentregistry.InstanceID(e.SessionID),
			Name:       e.Name,
			CWD:        e.CWD,
			State:      e.State,
			Status:     e.Status,
			StartedAt:  time.UnixMilli(e.StartedAt),
		})
	}
	return out, nil
}

func (s *ClaudeAgentProcessSupervisor) listEntries(ctx context.Context) ([]claudeAgentEntry, error) {
	out, err := s.runner.Run(ctx, s.binary, "agents", "--json")
	if err != nil {
		return nil, fmt.Errorf("list `claude agents --json`: %w", err)
	}
	var entries []claudeAgentEntry
	if err := json.Unmarshal([]byte(out), &entries); err != nil {
		return nil, fmt.Errorf("parse `claude agents --json`: %w", err)
	}
	return entries, nil
}
