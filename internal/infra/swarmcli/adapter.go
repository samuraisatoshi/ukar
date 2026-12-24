package swarmcli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

const defaultCLIMaxTurns = 30

// CommandFactory constructs an exec.Cmd for a worker invocation (injectable for tests).
type CommandFactory func(ctx context.Context, binary string, args []string, dir string, env []string) *exec.Cmd

// Config configures the headless CLI WorkerSessions adapter.
type Config struct {
	Endpoints      LocalEndpointConfig
	Emitter        swarm.SwarmEmitter
	Semaphore      *swarmapp.LocalPoolSemaphore
	WorkerContract string
	DefaultBinary  string // optional override
	DefaultTurns   int
	CommandFactory CommandFactory
}

type cliSession struct {
	id         string
	tag        swarmapp.SessionTag
	dir        string
	runner     RunnerKind
	providerID string
	modelID    string
	sandbox    string
	maxTurns   int
	extraEnv   map[string]string
	heldLocal  bool

	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan swarmapp.SessionEnd
}

// CLIWorkerSessions implements swarmapp.WorkerSessions via headless streaming CLI subprocesses.
type CLIWorkerSessions struct {
	cfg      Config
	mu       sync.Mutex
	seq      atomic.Int64
	sessions map[string]*cliSession
}

var _ swarmapp.WorkerSessions = (*CLIWorkerSessions)(nil)

// NewCLIWorkerSessions builds a CLIWorkerSessions adapter.
func NewCLIWorkerSessions(cfg Config) *CLIWorkerSessions {
	if cfg.DefaultTurns <= 0 {
		cfg.DefaultTurns = defaultCLIMaxTurns
	}
	if cfg.CommandFactory == nil {
		cfg.CommandFactory = func(ctx context.Context, binary string, args []string, dir string, env []string) *exec.Cmd {
			cmd := exec.CommandContext(ctx, binary, args...)
			cmd.Dir = dir
			cmd.Env = env
			return cmd
		}
	}
	return &CLIWorkerSessions{cfg: cfg, sessions: make(map[string]*cliSession)}
}

func (c *CLIWorkerSessions) Create(_ context.Context, req swarmapp.OpenSessionRequest) (string, error) {
	runner := NormalizeRunner(req.ProviderID + " " + req.ModelID)
	if strings.EqualFold(req.ProviderID, "magnitude") || strings.EqualFold(req.ProviderID, "ollama") {
		if strings.Contains(strings.ToLower(req.ModelID), "claude") {
			runner = RunnerClaude
		} else if strings.Contains(strings.ToLower(req.ModelID), "opencode") {
			runner = RunnerOpenCode
		}
	}
	maxTurns := req.MaxTurns
	if maxTurns <= 0 {
		maxTurns = c.cfg.DefaultTurns
	}
	id := fmt.Sprintf("cli-%d", c.seq.Add(1))
	s := &cliSession{
		id:         id,
		tag:        req.Tag,
		dir:        req.Directory,
		runner:     runner,
		providerID: req.ProviderID,
		modelID:    req.ModelID,
		sandbox:    req.Sandbox,
		maxTurns:   maxTurns,
		extraEnv:   req.Env,
		done:       make(chan swarmapp.SessionEnd, 1),
	}
	c.mu.Lock()
	c.sessions[id] = s
	c.mu.Unlock()
	return id, nil
}

func (c *CLIWorkerSessions) Prompt(ctx context.Context, runID, sessionID, text string) (int64, error) {
	s, ok := c.lookup(sessionID)
	if !ok {
		return 0, fmt.Errorf("swarmcli: unknown session %q", sessionID)
	}
	if c.cfg.Semaphore != nil && isLocalProvider(s.providerID) {
		if err := c.cfg.Semaphore.Acquire(s.tag.WorkerID); err != nil {
			return 0, err
		}
		s.heldLocal = true
	}
	if c.cfg.WorkerContract != "" && !strings.Contains(text, c.cfg.WorkerContract) {
		text = c.cfg.WorkerContract + "\n\n" + text
	}
	binary, args := c.buildCommand(s, text)
	envMap := BuildZeroKeyEnv(s.runner, s.providerID, c.cfg.Endpoints, s.tag, s.sandbox, s.extraEnv)
	env := mergeEnv(os.Environ(), envMap)

	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()

	cmd := c.cfg.CommandFactory(runCtx, binary, args, s.dir, env)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		c.releaseLocal(s)
		return 0, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		c.releaseLocal(s)
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		c.releaseLocal(s)
		return 0, fmt.Errorf("swarmcli: start %s: %w", binary, err)
	}

	go c.streamAndFinish(runCtx, runID, s, cmd, stdout, stderr)
	return time.Now().UnixMilli(), nil
}

func (c *CLIWorkerSessions) Await(ctx context.Context, _, sessionID string, _ int64) (swarmapp.SessionEnd, error) {
	s, ok := c.lookup(sessionID)
	if !ok {
		return swarmapp.SessionEnd{}, fmt.Errorf("swarmcli: unknown session %q", sessionID)
	}
	select {
	case end := <-s.done:
		return end, nil
	case <-ctx.Done():
		return swarmapp.SessionEnd{}, ctx.Err()
	}
}

func (c *CLIWorkerSessions) Abort(_ context.Context, _, sessionID string) error {
	s, ok := c.lookup(sessionID)
	if !ok {
		return nil
	}
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

func (c *CLIWorkerSessions) Delete(_ context.Context, _, sessionID string) error {
	c.mu.Lock()
	s, ok := c.sessions[sessionID]
	delete(c.sessions, sessionID)
	c.mu.Unlock()
	if ok {
		c.releaseLocal(s)
	}
	return nil
}

func (c *CLIWorkerSessions) Find(_ context.Context, runID string, tag swarmapp.SessionTag) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var ids []string
	for id, s := range c.sessions {
		if s.tag.RunID == runID && s.tag.Title() == tag.Title() {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (c *CLIWorkerSessions) streamAndFinish(ctx context.Context, runID string, s *cliSession, cmd *exec.Cmd, stdout, stderr io.ReadCloser) {
	defer c.releaseLocal(s)
	var lastErr string
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		ev, ok := ParseStreamLine(sc.Text())
		if !ok {
			continue
		}
		if ev.Kind == StreamError {
			lastErr = ev.Text
		}
		c.emitProgress(ctx, runID, s.tag.WorkerID, ev.Text)
	}
	errTail, _ := io.ReadAll(io.LimitReader(stderr, 1024))
	waitErr := cmd.Wait()

	var end swarmapp.SessionEnd
	switch {
	case ctx.Err() != nil:
		end = swarmapp.SessionEnd{Outcome: swarmapp.OutcomeInterrupted}
	case waitErr != nil:
		msg := strings.TrimSpace(lastErr)
		if msg == "" {
			msg = strings.TrimSpace(string(errTail))
		}
		if msg == "" {
			msg = waitErr.Error()
		}
		end = swarmapp.SessionEnd{Outcome: swarmapp.OutcomeFailed, ErrType: "cli_exit", ErrMessage: msg}
	case lastErr != "":
		end = swarmapp.SessionEnd{Outcome: swarmapp.OutcomeFailed, ErrType: "cli_error", ErrMessage: lastErr}
	default:
		end = swarmapp.SessionEnd{Outcome: swarmapp.OutcomeSucceeded}
	}
	select {
	case s.done <- end:
	default:
	}
}

func (c *CLIWorkerSessions) buildCommand(s *cliSession, prompt string) (string, []string) {
	bin := c.cfg.DefaultBinary
	switch s.runner {
	case RunnerClaude:
		if bin == "" {
			bin = "claude"
		}
		args := []string{"-p", prompt, "--output-format", "stream-json"}
		if s.modelID != "" {
			args = append(args, "--model", s.modelID)
		}
		return bin, args
	case RunnerOpenCode:
		if bin == "" {
			bin = "opencode"
		}
		args := []string{"run", "--format", "json", prompt}
		if s.modelID != "" {
			args = append(args, "--model", s.modelID)
		}
		return bin, args
	default:
		if bin == "" {
			bin = "grok"
		}
		args := []string{"-p", prompt, "--output-format", "stream-json", "--cwd", s.dir, "--no-subagents", "--max-turns", fmt.Sprintf("%d", s.maxTurns)}
		if s.sandbox != "" {
			args = append(args, "--sandbox", s.sandbox)
		}
		if s.modelID != "" {
			args = append(args, "--model", s.modelID)
		}
		return bin, args
	}
}

func (c *CLIWorkerSessions) emitProgress(ctx context.Context, runID, workerID, tail string) {
	if c.cfg.Emitter == nil || tail == "" {
		return
	}
	wid, err := swarm.NewWorkerID(workerID)
	if err != nil {
		return
	}
	_ = c.cfg.Emitter.Emit(ctx, swarm.SwarmEvent{
		ID:       fmt.Sprintf("cli-%s-%d", workerID, time.Now().UnixNano()),
		WorkerID: wid,
		RunID:    runID,
		At:       time.Now().UnixMilli(),
		Kind:     swarm.EventWorkerProgressed,
		Activity: swarm.NewWorkerActivity(tail, time.Now().UnixMilli()),
	})
}

func (c *CLIWorkerSessions) lookup(id string) (*cliSession, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.sessions[id]
	return s, ok
}

func (c *CLIWorkerSessions) releaseLocal(s *cliSession) {
	s.mu.Lock()
	held := s.heldLocal
	s.heldLocal = false
	s.mu.Unlock()
	if held && c.cfg.Semaphore != nil {
		c.cfg.Semaphore.Release(s.tag.WorkerID)
	}
}

func isLocalProvider(providerID string) bool {
	p := strings.ToLower(strings.TrimSpace(providerID))
	return p == "magnitude" || p == "ollama" || p == "local" || strings.HasPrefix(p, "local-")
}

func mergeEnv(base []string, overrides map[string]string) []string {
	m := make(map[string]string, len(base)+len(overrides))
	for _, kv := range base {
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			m[k] = v
		}
	}
	for k, v := range overrides {
		m[k] = v
	}
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	return out
}
