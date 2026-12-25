// Package swarmacp supervises Grok Build and compatible Agent Client Protocol (ACP)
// worker backends over authenticated loopback HTTP or stdio JSON-RPC 2.0.
package swarmacp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

const (
	TransportHTTP  = "http"
	TransportStdio = "stdio"

	defaultBinary         = "grok"
	defaultStartupTimeout = 15 * time.Second
)

// SupervisorConfig configures the local ACP process supervisor.
type SupervisorConfig struct {
	Binary         string
	Transport      string // "http" (default) or "stdio"
	CoreURL        string
	WorkspaceID    string
	StartupTimeout time.Duration
	ExtraArgs      []string
	// HealthCheck overrides the default GET /health readiness probe (tests).
	HealthCheck func(ctx context.Context, baseURL, token string) error
}

// Endpoint describes a running run-scoped ACP backend. Token stays in memory only.
type Endpoint struct {
	RunID     string
	Transport string
	URL       string
	Token     string
	PID       int
}

type managedProcess struct {
	endpoint Endpoint
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	stdout   io.ReadCloser
}

// Supervisor starts and stops one ACP backend process per swarm run.
type Supervisor struct {
	cfg     SupervisorConfig
	mu      sync.Mutex
	running map[string]*managedProcess
}

var _ swarmapp.BackendSupervisor = (*Supervisor)(nil)

// NewSupervisor creates an ACP Supervisor with safe defaults.
// Defaults to TransportStdio (ADR-016) because grok 2.0.21 agent stdio and
// agy 1.6.2 acp --stdio both support ACP JSON-RPC 2.0 protocolVersion 1 without
// requiring a native agent-serve build.
func NewSupervisor(cfg SupervisorConfig) *Supervisor {
	if strings.TrimSpace(cfg.Binary) == "" {
		cfg.Binary = defaultBinary
	}
	if strings.TrimSpace(cfg.Transport) == "" {
		cfg.Transport = TransportStdio
	}
	if cfg.StartupTimeout <= 0 {
		cfg.StartupTimeout = defaultStartupTimeout
	}
	if cfg.HealthCheck == nil {
		cfg.HealthCheck = defaultHealthCheck
	}
	return &Supervisor{cfg: cfg, running: make(map[string]*managedProcess)}
}

// RegisterExternal registers a pre-started ACP endpoint (useful for remote/test servers).
func (s *Supervisor) RegisterExternal(runID string, ep Endpoint) {
	ep.RunID = runID
	if ep.Transport == "" {
		ep.Transport = TransportHTTP
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running[runID] = &managedProcess{endpoint: ep}
}

// Endpoint returns the active backend endpoint for runID.
func (s *Supervisor) Endpoint(runID string) (Endpoint, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mp, ok := s.running[runID]
	if !ok {
		return Endpoint{}, false
	}
	return mp.endpoint, true
}

// Stdio returns the connected stdio pipes when runID uses stdio transport.
func (s *Supervisor) Stdio(runID string) (io.ReadCloser, io.WriteCloser, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mp, ok := s.running[runID]
	if !ok || mp.stdout == nil || mp.stdin == nil {
		return nil, nil, false
	}
	return mp.stdout, mp.stdin, true
}

// EnsureBackend starts an ACP backend for runID if none is already active.
func (s *Supervisor) EnsureBackend(ctx context.Context, runID string, _ swarm.RuntimeKind) error {
	if strings.TrimSpace(runID) == "" {
		return fmt.Errorf("swarmacp: runID is required")
	}
	s.mu.Lock()
	if _, ok := s.running[runID]; ok {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	var (
		mp  *managedProcess
		err error
	)
	switch strings.ToLower(s.cfg.Transport) {
	case TransportStdio:
		mp, err = s.startStdio(ctx, runID)
	case TransportHTTP:
		mp, err = s.startHTTP(ctx, runID)
	default:
		return fmt.Errorf("swarmacp: unsupported transport %q", s.cfg.Transport)
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	if _, exists := s.running[runID]; exists {
		s.mu.Unlock()
		_ = stopManaged(mp)
		return nil
	}
	s.running[runID] = mp
	s.mu.Unlock()
	return nil
}

// StopBackend terminates the backend process for runID and removes its entry.
func (s *Supervisor) StopBackend(_ context.Context, runID string, _ swarm.RuntimeKind) error {
	s.mu.Lock()
	mp, ok := s.running[runID]
	if ok {
		delete(s.running, runID)
	}
	s.mu.Unlock()
	if !ok {
		return nil
	}
	return stopManaged(mp)
}

func (s *Supervisor) startHTTP(ctx context.Context, runID string) (*managedProcess, error) {
	addr, err := freeLoopbackAddr()
	if err != nil {
		return nil, fmt.Errorf("swarmacp: allocate loopback port: %w", err)
	}
	token, err := randomHexToken(24)
	if err != nil {
		return nil, fmt.Errorf("swarmacp: generate bearer token: %w", err)
	}
	args := append([]string{"agent", "serve", "--bind", addr, "--secret", token}, s.cfg.ExtraArgs...)
	cmd := exec.Command(s.cfg.Binary, args...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("swarmacp: start %s for run %q: %w", s.cfg.Binary, runID, err)
	}
	baseURL := "http://" + addr
	waitCtx, cancel := context.WithTimeout(ctx, s.cfg.StartupTimeout)
	defer cancel()
	if err := s.waitReady(waitCtx, baseURL, token); err != nil {
		_ = killProcess(cmd)
		return nil, fmt.Errorf("swarmacp: wait ready for run %q: %w", runID, err)
	}
	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	return &managedProcess{
		endpoint: Endpoint{RunID: runID, Transport: TransportHTTP, URL: baseURL, Token: token, PID: pid},
		cmd:      cmd,
	}, nil
}

func stdioArgsForBinary(binary string, extra []string) []string {
	base := strings.ToLower(filepath.Base(binary))
	var args []string
	if strings.HasPrefix(base, "agy") || strings.HasPrefix(base, "antigravity") {
		args = []string{"acp", "--stdio"}
	} else {
		args = []string{"agent", "stdio"}
	}
	return append(args, extra...)
}

func (s *Supervisor) startStdio(_ context.Context, runID string) (*managedProcess, error) {
	args := stdioArgsForBinary(s.cfg.Binary, s.cfg.ExtraArgs)
	cmd := exec.Command(s.cfg.Binary, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("swarmacp: stdin pipe for run %q: %w", runID, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("swarmacp: stdout pipe for run %q: %w", runID, err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("swarmacp: start stdio %s for run %q: %w", s.cfg.Binary, runID, err)
	}
	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	return &managedProcess{
		endpoint: Endpoint{RunID: runID, Transport: TransportStdio, PID: pid},
		cmd:      cmd,
		stdin:    stdin,
		stdout:   stdout,
	}, nil
}

func (s *Supervisor) waitReady(ctx context.Context, baseURL, token string) error {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	var lastErr error
	for {
		if err := s.cfg.HealthCheck(ctx, baseURL, token); err == nil {
			return nil
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w (last probe: %v)", ctx.Err(), lastErr)
		case <-ticker.C:
		}
	}
}

func defaultHealthCheck(ctx context.Context, baseURL, token string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/health", nil)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("health status %d", resp.StatusCode)
	}
	return nil
}

func stopManaged(mp *managedProcess) error {
	if mp == nil {
		return nil
	}
	if mp.stdin != nil {
		_ = mp.stdin.Close()
	}
	if mp.stdout != nil {
		_ = mp.stdout.Close()
	}
	if mp.cmd != nil {
		return killProcess(mp.cmd)
	}
	return nil
}

func killProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	err := cmd.Process.Kill()
	_ = cmd.Wait()
	if err != nil && !strings.Contains(err.Error(), "process already finished") {
		return err
	}
	return nil
}

func freeLoopbackAddr() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr, nil
}

func randomHexToken(bytesLen int) (string, error) {
	buf := make([]byte, bytesLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
