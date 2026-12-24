package pty

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/creack/pty"
	"github.com/google/uuid"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
)

const (
	// scrollbackSize is how much terminal output a session keeps for clients that attach or reattach.
	scrollbackSize = 256 * 1024
	// subscriberBuffer is how many output chunks a client may fall behind before it is cut loose.
	subscriberBuffer    = 64
	defaultTerminalIdle = 4 * time.Hour
	defaultTerminalMax  = 8
	// exitedGrace is how long a session whose program exited stays listed, so the user can see it ended.
	exitedGrace = 10 * time.Minute
)

// terminalLauncher returns the argv that starts a profile's program.
type terminalLauncher func() ([]string, error)

type terminalSub struct{ ch chan domainpty.OutputChunk }

// terminalState is what a terminal session has beyond a generic PTY session: its scrollback with absolute offsets,
// the clients attached to it, its window size and its activity clock.
type terminalState struct {
	profile      domainpty.TerminalProfile
	file         *os.File
	lastActivity atomic.Int64 // unix nanoseconds of the last input or output

	sizeMu     sync.Mutex
	rows, cols uint16

	outMu      sync.Mutex
	scroll     []byte
	scrollBase int64 // absolute offset of scroll[0]
	total      int64 // absolute offset one past the last byte
	subs       map[*terminalSub]struct{}
	exited     bool
	exitedAt   time.Time
	ended      chan struct{}
}

func newTerminalState(profile domainpty.TerminalProfile, file *os.File, rows, cols uint16) *terminalState {
	t := &terminalState{
		profile: profile, file: file, rows: rows, cols: cols,
		subs: make(map[*terminalSub]struct{}), ended: make(chan struct{}),
	}
	t.touch()
	return t
}

func (t *terminalState) touch() { t.lastActivity.Store(time.Now().UnixNano()) }

// publish appends output to the scrollback and hands it to every attached client. A client whose buffer is full
// is cut loose instead of waiting for: the program must never block on a slow browser. The client reattaches from
// the offset it last received and the scrollback fills the gap.
func (t *terminalState) publish(p []byte) {
	data := append([]byte(nil), p...)
	t.outMu.Lock()
	defer t.outMu.Unlock()
	t.touch()
	chunk := domainpty.OutputChunk{Offset: t.total, Data: data}
	t.scroll = append(t.scroll, data...)
	t.total += int64(len(data))
	if over := len(t.scroll) - scrollbackSize; over > 0 {
		t.scroll = append(t.scroll[:0], t.scroll[over:]...)
		t.scrollBase += int64(over)
	}
	for sub := range t.subs {
		select {
		case sub.ch <- chunk:
		default:
			delete(t.subs, sub)
			close(sub.ch)
		}
	}
}

// finish records that the program exited and ends every client's live stream.
func (t *terminalState) finish() {
	t.outMu.Lock()
	defer t.outMu.Unlock()
	if t.exited {
		return
	}
	t.exited = true
	t.exitedAt = time.Now()
	// Ended first: a client that sees its live channel close then checks Ended to tell an exit (closed) from
	// having fallen behind (still open), so it must never be observed open after an exit.
	close(t.ended)
	for sub := range t.subs {
		delete(t.subs, sub)
		close(sub.ch)
	}
}

// attach snapshots the scrollback from offset from and registers for live output under one lock, so the replay and
// the live stream neither overlap nor leave a gap.
func (t *terminalState) attach(from int64) *domainpty.TerminalStream {
	t.outMu.Lock()
	defer t.outMu.Unlock()

	truncated := from < t.scrollBase
	start := from
	if start < t.scrollBase {
		start = t.scrollBase
	}
	if start > t.total {
		start = t.total
	}
	sub := &terminalSub{ch: make(chan domainpty.OutputChunk, subscriberBuffer)}
	if t.exited {
		close(sub.ch)
	} else {
		t.subs[sub] = struct{}{}
	}
	return &domainpty.TerminalStream{
		Replay:     append([]byte(nil), t.scroll[start-t.scrollBase:]...),
		ReplayFrom: start,
		Truncated:  truncated,
		Live:       sub.ch,
		Ended:      t.ended,
		Detach:     func() { t.detach(sub) },
	}
}

func (t *terminalState) detach(sub *terminalSub) {
	t.outMu.Lock()
	defer t.outMu.Unlock()
	if _, ok := t.subs[sub]; ok {
		delete(t.subs, sub)
		close(sub.ch)
	}
}

func (t *terminalState) hasExited() (bool, time.Time) {
	t.outMu.Lock()
	defer t.outMu.Unlock()
	return t.exited, t.exitedAt
}

var _ domainpty.TerminalPort = (*InMemorySessionManager)(nil)

// registerTerminalProfile adds or replaces the launcher for a profile. Production uses the fixed table from
// defaultTerminalLaunchers; tests register stand-ins.
func (m *InMemorySessionManager) registerTerminalProfile(p domainpty.TerminalProfile, l terminalLauncher) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.terminalLaunchers[p] = l
}

// SetLogger sets the logger that records terminal start and end. Only identifiers are ever logged: never what
// was typed or shown.
func (m *InMemorySessionManager) SetLogger(l *slog.Logger) {
	if l != nil {
		m.log = l
	}
}

func (m *InMemorySessionManager) TerminalProfiles() []domainpty.TerminalProfile {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domainpty.TerminalProfile, 0, len(m.terminalLaunchers))
	for p := range m.terminalLaunchers {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func (m *InMemorySessionManager) StartTerminal(_ context.Context, req domainpty.TerminalStartRequest) (domainpty.TerminalSession, error) {
	var none domainpty.TerminalSession
	if runtime.GOOS == "windows" {
		return none, domainpty.ErrTerminalUnsupported
	}
	m.mu.RLock()
	launch, ok := m.terminalLaunchers[req.Profile]
	m.mu.RUnlock()
	if !ok {
		return none, fmt.Errorf("%w: %q", domainpty.ErrTerminalProfileUnknown, req.Profile)
	}
	if err := validateTerminalDir(req.Dir); err != nil {
		return none, err
	}
	if m.runningTerminals() >= m.terminalMax {
		return none, domainpty.ErrTerminalLimit
	}
	argv, err := launch()
	if err != nil {
		return none, fmt.Errorf("pty: terminal launch: %w", err)
	}
	rows, cols := clampTerminalSize(req.Rows, req.Cols)

	cmd := exec.Command(argv[0], argv[1:]...) //nolint:gosec // argv comes from the fixed launcher table, never from the request
	cmd.Dir = req.Dir
	cmd.Env = terminalEnv(os.Environ())
	file, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: rows, Cols: cols})
	if err != nil {
		return none, fmt.Errorf("pty.Start: %w", err)
	}

	id := uuid.New().String()
	s := &activeSession{
		meta: domainpty.PTYSession{
			ID: id, WorkspaceID: req.WorkspaceID, Command: string(req.Profile),
			Status: domainpty.SessionStatusRunning, CreatedAt: time.Now(),
		},
		ptmx:     file,
		cmd:      cmd,
		waitDone: make(chan struct{}),
		term:     newTerminalState(req.Profile, file, rows, cols),
	}
	go func() {
		_ = s.cmd.Wait()
		close(s.waitDone)
	}()
	go s.drain()

	m.mu.Lock()
	m.sessions[id] = s
	m.mu.Unlock()
	m.log.Info("terminal session started", "session", id, "workspace", req.WorkspaceID, "profile", string(req.Profile))
	return m.terminalInfo(s), nil
}

func (m *InMemorySessionManager) ListTerminals(_ context.Context, workspaceID string) ([]domainpty.TerminalSession, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domainpty.TerminalSession, 0)
	for _, s := range m.sessions {
		if s.term != nil && !s.closed && (workspaceID == "" || s.meta.WorkspaceID == workspaceID) {
			out = append(out, m.terminalInfo(s))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *InMemorySessionManager) TerminalInput(_ context.Context, id string, data []byte) error {
	s, err := m.getTerminal(id)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	s.term.touch()
	if _, err := s.ptmx.Write(data); err != nil {
		return fmt.Errorf("pty: terminal input: %w", err)
	}
	return nil
}

func (m *InMemorySessionManager) ResizeTerminal(_ context.Context, id string, rows, cols uint16) error {
	s, err := m.getTerminal(id)
	if err != nil {
		return err
	}
	rows, cols = clampTerminalSize(rows, cols)
	t := s.term
	t.sizeMu.Lock()
	defer t.sizeMu.Unlock()
	if err := pty.Setsize(t.file, &pty.Winsize{Rows: rows, Cols: cols}); err != nil {
		return fmt.Errorf("pty: terminal resize: %w", err)
	}
	t.rows, t.cols = rows, cols
	t.touch()
	return nil
}

func (m *InMemorySessionManager) AttachTerminal(_ context.Context, id string, from int64) (*domainpty.TerminalStream, error) {
	s, err := m.getTerminal(id)
	if err != nil {
		return nil, err
	}
	return s.term.attach(from), nil
}

func (m *InMemorySessionManager) CloseTerminal(_ context.Context, id string) error {
	m.mu.Lock()
	s, ok := m.sessions[id]
	if ok && s.term != nil {
		delete(m.sessions, id)
	} else {
		ok = false
	}
	m.mu.Unlock()
	if !ok {
		return domainpty.ErrSessionNotFound
	}
	s.closed = true
	_ = s.ptmx.Close()
	_ = s.cmd.Process.Kill()
	s.term.finish()
	m.auditEnded(s, "closed")
	return nil
}

// getTerminal finds a live terminal session; sessions started through the generic PTY tools are not terminals.
func (m *InMemorySessionManager) getTerminal(id string) (*activeSession, error) {
	m.mu.RLock()
	s, ok := m.sessions[id]
	m.mu.RUnlock()
	if !ok || s.closed || s.term == nil {
		return nil, domainpty.ErrSessionNotFound
	}
	return s, nil
}

func (m *InMemorySessionManager) terminalInfo(s *activeSession) domainpty.TerminalSession {
	t := s.term
	t.sizeMu.Lock()
	rows, cols := t.rows, t.cols
	t.sizeMu.Unlock()
	exited, _ := t.hasExited()
	return domainpty.TerminalSession{
		ID: s.meta.ID, WorkspaceID: s.meta.WorkspaceID, Profile: t.profile,
		Rows: rows, Cols: cols, CreatedAt: s.meta.CreatedAt,
		LastActivity: time.Unix(0, t.lastActivity.Load()), Running: !exited,
	}
}

// runningTerminals counts terminal sessions whose program is still running.
func (m *InMemorySessionManager) runningTerminals() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	n := 0
	for _, s := range m.sessions {
		if s.term == nil || s.closed {
			continue
		}
		if exited, _ := s.term.hasExited(); !exited {
			n++
		}
	}
	return n
}

// sessionExpired decides whether the reaper should end a session. Generic sessions live for their TTL. A terminal
// is a working session with no fixed lifetime: it ends after sitting idle too long, or a while after its program
// exited.
func (m *InMemorySessionManager) sessionExpired(s *activeSession) bool {
	if s.term == nil {
		return time.Since(s.meta.CreatedAt) > s.meta.TTL
	}
	if exited, at := s.term.hasExited(); exited {
		return time.Since(at) > exitedGrace
	}
	return time.Since(time.Unix(0, s.term.lastActivity.Load())) > m.terminalIdle
}

// auditEnded records that a terminal session ended and why. Only identifiers are logged.
func (m *InMemorySessionManager) auditEnded(s *activeSession, reason string) {
	if s.term == nil {
		return
	}
	m.log.Info("terminal session ended", "session", s.meta.ID, "workspace", s.meta.WorkspaceID,
		"profile", string(s.term.profile), "reason", reason)
}

func envMinutes(name string, def time.Duration) time.Duration {
	if mins, err := strconv.Atoi(os.Getenv(name)); err == nil && mins > 0 {
		return time.Duration(mins) * time.Minute
	}
	return def
}

func envPositiveInt(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n > 0 {
		return n
	}
	return def
}
