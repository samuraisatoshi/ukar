package pty

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"
	"github.com/google/uuid"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
)

const ringBufSize = 64 * 1024 // 64 KiB read buffer per session

// activeSession holds the live state of one PTY session.
type activeSession struct {
	meta   domainpty.PTYSession
	ptmx   io.ReadWriteCloser
	cmd    *exec.Cmd
	buf    []byte
	bufMu  sync.Mutex
	closed bool
	// waitDone is closed once cmd.Wait() returns. Unlike WorkspacePtyRunner's
	// one-shot Run(), no caller here needs the exit result — the channel exists
	// only so exactly one Wait() call is ever made per session (calling it
	// twice on the same *exec.Cmd is undefined), regardless of which of the 3
	// termination paths (Close, reaper/TTL, natural EOF) reaches it first.
	waitDone chan struct{}
	// term is set for console terminal sessions and nil for sessions opened through the PTY tools.
	term *terminalState
}

// InMemorySessionManager manages interactive PTY sessions in-memory.
type InMemorySessionManager struct {
	mu         sync.RWMutex
	sessions   map[string]*activeSession
	defaultTTL time.Duration // global default; overridden per-session by ttl_minutes

	// Console terminals (terminal_manager.go): the launchable profiles, the idle limit after which a terminal is
	// reaped, the cap on running terminals and the logger that audits start and end (identifiers only).
	terminalLaunchers map[domainpty.TerminalProfile]terminalLauncher
	terminalIdle      time.Duration
	terminalMax       int
	log               *slog.Logger
}

var _ domainpty.SessionManagerPort = (*InMemorySessionManager)(nil)

// NewInMemorySessionManager creates a manager whose default TTL is resolved from
// UKAR_PTY_SESSION_TTL (minutes) → domainpty.DefaultSessionTTL (120 min).
func NewInMemorySessionManager() *InMemorySessionManager {
	ttl := domainpty.DefaultSessionTTL
	if raw := os.Getenv("UKAR_PTY_SESSION_TTL"); raw != "" {
		if mins, err := strconv.Atoi(raw); err == nil && mins > 0 {
			ttl = time.Duration(mins) * time.Minute
		}
	}
	m := &InMemorySessionManager{
		sessions:          make(map[string]*activeSession),
		defaultTTL:        ttl,
		terminalLaunchers: defaultTerminalLaunchers(),
		terminalIdle:      envMinutes("UKAR_TERMINAL_IDLE_MINUTES", defaultTerminalIdle),
		terminalMax:       envPositiveInt("UKAR_TERMINAL_MAX_SESSIONS", defaultTerminalMax),
		log:               slog.Default(),
	}
	go m.reaper()
	return m
}

// reaper closes sessions that have exceeded their individual TTL.
func (m *InMemorySessionManager) reaper() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		m.reapExpired()
	}
}

// reapExpired runs a single expiry sweep. Split out from reaper()'s ticker
// loop so tests can trigger a sweep deterministically without waiting on the
// real 5-minute timer.
func (m *InMemorySessionManager) reapExpired() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, s := range m.sessions {
		if s.closed || !m.sessionExpired(s) {
			continue
		}
		s.closed = true
		_ = s.ptmx.Close()
		_ = s.cmd.Process.Kill()
		delete(m.sessions, id)
		m.auditEnded(s, "expired")
	}
}

func (m *InMemorySessionManager) Start(_ context.Context, workspaceID, command, sessionContext, expectedResult string, ttl time.Duration) (string, error) {
	if _, ok := domainpty.AllowedCommands[command]; !ok {
		allowed := make([]string, 0, len(domainpty.AllowedCommands))
		for k := range domainpty.AllowedCommands {
			allowed = append(allowed, k)
		}
		return "", fmt.Errorf("pty: command %q not in allowlist (%s)", command, strings.Join(allowed, ", "))
	}

	effectiveTTL := m.defaultTTL
	if ttl > 0 {
		effectiveTTL = ttl
	}

	cmd := exec.Command(command) //nolint:gosec — allowlist-guarded above
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		return "", fmt.Errorf("pty.Start: %w", err)
	}

	id := uuid.New().String()
	s := &activeSession{
		meta: domainpty.PTYSession{
			ID:             id,
			WorkspaceID:    workspaceID,
			Command:        command,
			Status:         domainpty.SessionStatusRunning,
			CreatedAt:      time.Now(),
			Context:        sessionContext,
			ExpectedResult: expectedResult,
			TTL:            effectiveTTL,
		},
		ptmx:     ptmx,
		cmd:      cmd,
		buf:      make([]byte, 0, ringBufSize),
		waitDone: make(chan struct{}),
	}

	// cmd.Wait() runs decoupled from drain(), reaper() and Close() — CD-PTY-
	// SESSION-MANAGER-WAIT. Whichever of the 3 termination paths kills or
	// closes the process first, this goroutine reaps it: Kill() (reaper/Close)
	// or the process exiting on its own both make Wait() return. Without this,
	// none of those 3 paths ever collected the exit status, leaving a zombie.
	go func() {
		_ = s.cmd.Wait()
		close(s.waitDone)
	}()

	// background reader drains PTY output into the ring buffer
	go s.drain()

	m.mu.Lock()
	m.sessions[id] = s
	m.mu.Unlock()
	return id, nil
}

func (s *activeSession) drain() {
	buf := make([]byte, 4096)
	for {
		n, err := s.ptmx.Read(buf)
		if n > 0 {
			if s.term != nil {
				// A terminal keeps its own scrollback with absolute offsets and streams to attached clients.
				s.term.publish(buf[:n])
			} else {
				s.bufMu.Lock()
				s.buf = append(s.buf, buf[:n]...)
				if len(s.buf) > ringBufSize {
					s.buf = s.buf[len(s.buf)-ringBufSize:]
				}
				s.bufMu.Unlock()
			}
		}
		if err != nil {
			if s.term != nil {
				s.term.finish()
			}
			return
		}
	}
}

func (m *InMemorySessionManager) Write(_ context.Context, sessionID, data string) error {
	s, err := m.get(sessionID)
	if err != nil {
		return err
	}
	_, err = io.WriteString(s.ptmx, data)
	return err
}

func (m *InMemorySessionManager) Read(_ context.Context, sessionID string) (string, error) {
	s, err := m.get(sessionID)
	if err != nil {
		return "", err
	}
	s.bufMu.Lock()
	out := string(s.buf)
	s.buf = s.buf[:0]
	s.bufMu.Unlock()
	return out, nil
}

func (m *InMemorySessionManager) Close(_ context.Context, sessionID string) error {
	m.mu.Lock()
	s, ok := m.sessions[sessionID]
	if ok && s.term == nil {
		delete(m.sessions, sessionID)
	}
	m.mu.Unlock()
	if !ok || s.term != nil {
		return domainpty.ErrSessionNotFound
	}
	s.closed = true
	_ = s.ptmx.Close()
	_ = s.cmd.Process.Kill()
	return nil
}

func (m *InMemorySessionManager) List(_ context.Context, workspaceID string) ([]domainpty.PTYSession, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domainpty.PTYSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		if s.term == nil && (workspaceID == "" || s.meta.WorkspaceID == workspaceID) {
			out = append(out, s.meta)
		}
	}
	return out, nil
}

func (m *InMemorySessionManager) Get(_ context.Context, sessionID string) (*domainpty.PTYSession, error) {
	s, err := m.get(sessionID)
	if err != nil {
		return nil, err
	}
	meta := s.meta
	return &meta, nil
}

func (m *InMemorySessionManager) get(sessionID string) (*activeSession, error) {
	m.mu.RLock()
	s, ok := m.sessions[sessionID]
	m.mu.RUnlock()
	if !ok || s.closed || s.term != nil { // terminals belong to the console, not to the PTY tools
		return nil, domainpty.ErrSessionNotFound
	}
	return s, nil
}
