package pty

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
)

// Terminal sessions (CD-WEB-MC-TERMINAL-PANEL): the console runs Claude Code or OpenCode in a real PTY. These tests
// drive a real /bin/sh through the same code path; only the launch command differs from production.

const shProfile domainpty.TerminalProfile = "sh"

func newTerminalTestManager(t *testing.T) *InMemorySessionManager {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("terminals are not supported on windows")
	}
	m := NewInMemorySessionManager()
	m.registerTerminalProfile(shProfile, func() ([]string, error) { return []string{"/bin/sh"}, nil })
	return m
}

func startTerminalSh(t *testing.T, m *InMemorySessionManager, dir string, rows, cols uint16) domainpty.TerminalSession {
	t.Helper()
	s, err := m.StartTerminal(context.Background(), domainpty.TerminalStartRequest{WorkspaceID: "WS", Profile: shProfile, Dir: dir, Rows: rows, Cols: cols})
	if err != nil {
		t.Fatalf("StartTerminal: %v", err)
	}
	t.Cleanup(func() { _ = m.CloseTerminal(context.Background(), s.ID) })
	return s
}

// waitTerminalOutput reads the replay and then live output until want appears, and returns everything read.
func waitTerminalOutput(t *testing.T, st *domainpty.TerminalStream, want string) string {
	t.Helper()
	got := string(st.Replay)
	deadline := time.After(10 * time.Second)
	for !strings.Contains(got, want) {
		select {
		case c, ok := <-st.Live:
			if !ok {
				t.Fatalf("stream closed before %q appeared; got %q", want, got)
			}
			got += string(c.Data)
		case <-time.After(10 * time.Second):
			t.Fatalf("timed out waiting for %q; got %q", want, got)
		case <-deadline:
			t.Fatalf("timed out waiting for %q; got %q", want, got)
		}
	}
	return got
}

func attach(t *testing.T, m *InMemorySessionManager, id string, from int64) *domainpty.TerminalStream {
	t.Helper()
	st, err := m.AttachTerminal(context.Background(), id, from)
	if err != nil {
		t.Fatalf("AttachTerminal: %v", err)
	}
	t.Cleanup(st.Detach)
	return st
}

func send(t *testing.T, m *InMemorySessionManager, id, line string) {
	t.Helper()
	if err := m.TerminalInput(context.Background(), id, []byte(line)); err != nil {
		t.Fatalf("TerminalInput: %v", err)
	}
}

func TestTerminal_StartsInTheWorkspaceDirectory(t *testing.T) {
	m := newTerminalTestManager(t)
	dir := t.TempDir()
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := startTerminalSh(t, m, dir, 0, 0)
	st := attach(t, m, s.ID, 0)

	send(t, m, s.ID, "pwd\n")
	waitTerminalOutput(t, st, want)
}

func TestTerminal_ResizeReachesTheProgram(t *testing.T) {
	m := newTerminalTestManager(t)
	s := startTerminalSh(t, m, t.TempDir(), 30, 100)
	if s.Rows != 30 || s.Cols != 100 {
		t.Fatalf("session reports %dx%d, want 30x100", s.Rows, s.Cols)
	}
	st := attach(t, m, s.ID, 0)

	send(t, m, s.ID, "stty size\n")
	waitTerminalOutput(t, st, "30 100")

	if err := m.ResizeTerminal(context.Background(), s.ID, 40, 120); err != nil {
		t.Fatalf("ResizeTerminal: %v", err)
	}
	send(t, m, s.ID, "stty size\n")
	waitTerminalOutput(t, st, "40 120")

	list, err := m.ListTerminals(context.Background(), "WS")
	if err != nil || len(list) != 1 || list[0].Rows != 40 || list[0].Cols != 120 {
		t.Fatalf("list after resize = %+v, %v; want one session at 40x120", list, err)
	}
}

func TestTerminal_DoesNotInheritTheCoresSecrets(t *testing.T) {
	t.Setenv("UKAR_API_TOKEN", "tok-123456")
	t.Setenv("AZURE_DEVOPS_PAT", "pat-123456")
	t.Setenv("PGPASSWORD", "pw-123456")
	t.Setenv("NODE_PATH", "/keep/this")
	m := newTerminalTestManager(t)
	s := startTerminalSh(t, m, t.TempDir(), 0, 0)
	st := attach(t, m, s.ID, 0)

	send(t, m, s.ID, "env; echo DONE-$((1+1))\n")
	out := waitTerminalOutput(t, st, "DONE-2")

	for _, secret := range []string{"tok-123456", "pat-123456", "pw-123456", "UKAR_API_TOKEN"} {
		if strings.Contains(out, secret) {
			t.Errorf("the terminal's environment leaked %q", secret)
		}
	}
	for _, want := range []string{"TERM=xterm-256color", "COLORTERM=truecolor", "NODE_PATH=/keep/this"} {
		if !strings.Contains(out, want) {
			t.Errorf("the terminal's environment is missing %q", want)
		}
	}
}

func TestTerminal_ReattachReplaysTheScrollbackWithoutGaps(t *testing.T) {
	m := newTerminalTestManager(t)
	s := startTerminalSh(t, m, t.TempDir(), 0, 0)

	first := attach(t, m, s.ID, 0)
	send(t, m, s.ID, "echo first-$((1+1))\n")
	out := waitTerminalOutput(t, first, "first-2")
	first.Detach()
	end := first.ReplayFrom + int64(len(out))

	// A new client sees what it missed...
	again := attach(t, m, s.ID, 0)
	if !strings.Contains(string(again.Replay), "first-2") || again.ReplayFrom != 0 || again.Truncated {
		t.Fatalf("replay from 0 = %q (from %d, truncated %v), want the earlier output", again.Replay, again.ReplayFrom, again.Truncated)
	}

	// ...and a client that kept its offset gets only what is new, starting exactly there.
	resumed := attach(t, m, s.ID, end)
	if strings.Contains(string(resumed.Replay), "first-2") || resumed.ReplayFrom != end {
		t.Fatalf("resume from %d replayed %q starting at %d", end, resumed.Replay, resumed.ReplayFrom)
	}
	send(t, m, s.ID, "echo second-$((2+1))\n")
	got := waitTerminalOutput(t, resumed, "second-3")
	if strings.Contains(got, "first-2") {
		t.Fatalf("resumed stream repeated earlier output: %q", got)
	}
}

func TestTerminal_SlowClientNeverBlocksTheProgram(t *testing.T) {
	m := newTerminalTestManager(t)
	s := startTerminalSh(t, m, t.TempDir(), 0, 0)
	slow := attach(t, m, s.ID, 0) // never read

	send(t, m, s.ID, "yes abcdefghij | head -n 300000; echo END-$((9+1))\n")

	deadline := time.Now().Add(20 * time.Second)
	for {
		fresh, err := m.AttachTerminal(context.Background(), s.ID, 0)
		if err != nil {
			t.Fatalf("AttachTerminal: %v", err)
		}
		done := strings.Contains(string(fresh.Replay), "END-10")
		fresh.Detach()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the program never finished: a client that does not read blocked it")
		}
		time.Sleep(50 * time.Millisecond)
	}

	// The slow client was cut loose: its live channel ends, and it can reattach from where it was.
	closed := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-slow.Live:
			if ok {
				continue
			}
			return
		case <-closed:
			t.Fatal("the slow client's live channel was never closed")
		}
	}
}

func TestTerminal_ExitEndsTheStreamAndMarksTheSessionStopped(t *testing.T) {
	m := newTerminalTestManager(t)
	m.registerTerminalProfile("quick", func() ([]string, error) { return []string{"/bin/sh", "-c", "echo bye-$((3+4))"}, nil })
	s, err := m.StartTerminal(context.Background(), domainpty.TerminalStartRequest{WorkspaceID: "WS", Profile: "quick", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.CloseTerminal(context.Background(), s.ID) })
	st := attach(t, m, s.ID, 0)

	waitTerminalOutput(t, st, "bye-7")
	select {
	case <-st.Ended:
	case <-time.After(5 * time.Second):
		t.Fatal("Ended was not closed after the program exited")
	}
	list, _ := m.ListTerminals(context.Background(), "WS")
	if len(list) != 1 || list[0].Running {
		t.Fatalf("list = %+v, want one session reported as not running", list)
	}

	// A client that attaches after the exit still gets the output and an already-ended stream.
	late := attach(t, m, s.ID, 0)
	if !strings.Contains(string(late.Replay), "bye-7") {
		t.Fatalf("late attach replay = %q, want the output", late.Replay)
	}
	select {
	case <-late.Ended:
	default:
		t.Fatal("late attach to an exited session must be already ended")
	}
}

func TestTerminal_IdleSessionsAreReapedAndActiveOnesKept(t *testing.T) {
	m := newTerminalTestManager(t)
	m.terminalIdle = time.Minute
	idle := startTerminalSh(t, m, t.TempDir(), 0, 0)
	busy := startTerminalSh(t, m, t.TempDir(), 0, 0)

	sessionByID(t, m, idle.ID).term.lastActivity.Store(time.Now().Add(-2 * time.Minute).UnixNano())
	m.reapExpired()

	list, _ := m.ListTerminals(context.Background(), "WS")
	if len(list) != 1 || list[0].ID != busy.ID {
		t.Fatalf("after the sweep the sessions are %+v, want only the one with recent activity", list)
	}
	if err := m.TerminalInput(context.Background(), idle.ID, []byte("x")); !errors.Is(err, domainpty.ErrSessionNotFound) {
		t.Fatalf("input to a reaped session = %v, want ErrSessionNotFound", err)
	}

	// Typing counts as activity: input refreshes the idle clock.
	sessionByID(t, m, busy.ID).term.lastActivity.Store(time.Now().Add(-2 * time.Minute).UnixNano())
	send(t, m, busy.ID, "\n")
	m.reapExpired()
	if list, _ = m.ListTerminals(context.Background(), "WS"); len(list) != 1 {
		t.Fatalf("a session that just received input was reaped: %+v", list)
	}
}

func TestTerminal_LimitAndValidation(t *testing.T) {
	m := newTerminalTestManager(t)
	m.terminalMax = 1
	ctx := context.Background()
	dir := t.TempDir()

	first := startTerminalSh(t, m, dir, 0, 0)
	if _, err := m.StartTerminal(ctx, domainpty.TerminalStartRequest{WorkspaceID: "WS", Profile: shProfile, Dir: dir}); !errors.Is(err, domainpty.ErrTerminalLimit) {
		t.Errorf("second session with a limit of 1 = %v, want ErrTerminalLimit", err)
	}
	if err := m.CloseTerminal(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	m.terminalMax = 8

	for name, req := range map[string]domainpty.TerminalStartRequest{
		"unknown profile":    {WorkspaceID: "WS", Profile: "rm -rf /", Dir: dir},
		"relative directory": {WorkspaceID: "WS", Profile: shProfile, Dir: "relative/dir"},
		"missing directory":  {WorkspaceID: "WS", Profile: shProfile, Dir: filepath.Join(dir, "nope")},
		"empty directory":    {WorkspaceID: "WS", Profile: shProfile, Dir: ""},
	} {
		_, err := m.StartTerminal(ctx, req)
		if err == nil {
			t.Errorf("%s: started a session, want an error", name)
		}
	}
	if _, err := m.StartTerminal(ctx, domainpty.TerminalStartRequest{WorkspaceID: "WS", Profile: "rm -rf /", Dir: dir}); !errors.Is(err, domainpty.ErrTerminalProfileUnknown) {
		t.Errorf("unknown profile = %v, want ErrTerminalProfileUnknown", err)
	}
	if _, err := m.StartTerminal(ctx, domainpty.TerminalStartRequest{WorkspaceID: "WS", Profile: shProfile, Dir: "relative"}); !errors.Is(err, domainpty.ErrTerminalDir) {
		t.Errorf("relative dir = %v, want ErrTerminalDir", err)
	}
}

// A session an agent opened through the PTY tools is not the console's to type into.
func TestTerminal_OnlyOperatesOnTerminalSessions(t *testing.T) {
	m := newTerminalTestManager(t)
	ctx := context.Background()
	id, err := m.Start(ctx, "WS", "sh", "agent session", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close(ctx, id) })

	if err := m.TerminalInput(ctx, id, []byte("echo hi\n")); !errors.Is(err, domainpty.ErrSessionNotFound) {
		t.Errorf("TerminalInput on an agent session = %v, want ErrSessionNotFound", err)
	}
	if err := m.ResizeTerminal(ctx, id, 30, 100); !errors.Is(err, domainpty.ErrSessionNotFound) {
		t.Errorf("ResizeTerminal on an agent session = %v, want ErrSessionNotFound", err)
	}
	if _, err := m.AttachTerminal(ctx, id, 0); !errors.Is(err, domainpty.ErrSessionNotFound) {
		t.Errorf("AttachTerminal on an agent session = %v, want ErrSessionNotFound", err)
	}
	if err := m.CloseTerminal(ctx, id); !errors.Is(err, domainpty.ErrSessionNotFound) {
		t.Errorf("CloseTerminal on an agent session = %v, want ErrSessionNotFound", err)
	}
	if list, _ := m.ListTerminals(ctx, "WS"); len(list) != 0 {
		t.Errorf("ListTerminals shows the agent session: %+v", list)
	}
	// The agent's own tools still reach it.
	if err := m.Write(ctx, id, "echo hi\n"); err != nil {
		t.Errorf("the PTY tools lost access to their own session: %v", err)
	}
}

func TestSensitiveEnvName(t *testing.T) {
	secret := []string{"UKAR_ADDR", "UKAR_API_TOKEN", "ukar_workspace_id", "AZURE_DEVOPS_PAT", "GITHUB_TOKEN", "OPENAI_API_KEY", "ANTHROPIC_API_KEY",
		"DATABASE_URL", "PGPASSWORD", "MY_DSN", "DB_PASSWORD", "CLIENT_SECRET", "AWS_SECRET_ACCESS_KEY", "SSH_PRIVATE_KEY", "PAT"}
	for _, name := range secret {
		if !sensitiveEnvName(name) {
			t.Errorf("%s must be treated as a secret", name)
		}
	}
	keep := []string{"PATH", "NODE_PATH", "GOPATH", "PYTHONPATH", "HOME", "USER", "SHELL", "LANG", "LC_ALL", "SSH_AUTH_SOCK", "TMPDIR", "EDITOR", "XDG_CONFIG_HOME", "TERM_PROGRAM"}
	for _, name := range keep {
		if sensitiveEnvName(name) {
			t.Errorf("%s is not a secret and must be kept", name)
		}
	}
}

func TestTerminalEnv(t *testing.T) {
	got := terminalEnv([]string{"PATH=/usr/bin", "TERM=dumb", "COLORTERM=no", "UKAR_API_TOKEN=x", "HOME=/h"})
	want := map[string]bool{"PATH=/usr/bin": true, "HOME=/h": true, "TERM=xterm-256color": true, "COLORTERM=truecolor": true, "LANG=en_US.UTF-8": true}
	if len(got) != len(want) {
		t.Fatalf("env = %v, want exactly %v", got, want)
	}
	for _, kv := range got {
		if !want[kv] {
			t.Errorf("unexpected env entry %q in %v", kv, got)
		}
	}

	kept := terminalEnv([]string{"LANG=pt_BR.UTF-8"})
	if strings.Join(kept, " ") != "LANG=pt_BR.UTF-8 TERM=xterm-256color COLORTERM=truecolor" {
		t.Errorf("an existing LANG must be kept as is, got %v", kept)
	}
	lc := terminalEnv([]string{"LC_ALL=de_DE.UTF-8"})
	for _, kv := range lc {
		if strings.HasPrefix(kv, "LANG=") {
			t.Errorf("LANG must not be added when LC_ALL is set: %v", lc)
		}
	}
}

func TestClampTerminalSize(t *testing.T) {
	for _, c := range []struct{ inR, inC, wantR, wantC uint16 }{
		{0, 0, 24, 80}, {1, 1, 2, 10}, {40, 120, 40, 120}, {9999, 9999, 500, 1000}, {0, 120, 24, 120},
	} {
		r, cc := clampTerminalSize(c.inR, c.inC)
		if r != c.wantR || cc != c.wantC {
			t.Errorf("clamp(%d,%d) = %d,%d want %d,%d", c.inR, c.inC, r, cc, c.wantR, c.wantC)
		}
	}
}

func TestTerminalShellAndLaunchCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no login shell on windows")
	}
	t.Setenv("SHELL", "/bin/sh")
	if got := terminalShell(); got != "/bin/sh" {
		t.Errorf("SHELL=/bin/sh resolved to %q", got)
	}
	for _, bad := range []string{"relative/zsh", "/usr/bin/fish", "/no/such/zsh", "", "/bin/sh -c evil"} {
		t.Setenv("SHELL", bad)
		got := terminalShell()
		if !filepath.IsAbs(got) || got == bad {
			t.Errorf("SHELL=%q must fall back to a known absolute shell, got %q", bad, got)
		}
	}

	if got := strings.Join(loginShellArgv("/bin/zsh", "claude"), " "); got != "/bin/zsh -l -i -c exec claude" {
		t.Errorf("zsh launch = %q", got)
	}
	if got := strings.Join(loginShellArgv("/bin/bash", "opencode"), " "); got != "/bin/bash -l -i -c exec opencode" {
		t.Errorf("bash launch = %q", got)
	}
	if got := strings.Join(loginShellArgv("/bin/sh", "claude"), " "); got != "/bin/sh -l -c exec claude" {
		t.Errorf("sh launch = %q", got)
	}

	m := NewInMemorySessionManager()
	got := m.TerminalProfiles()
	if len(got) != 2 || got[0] != domainpty.TerminalClaudeCode || got[1] != domainpty.TerminalOpenCode {
		t.Errorf("default profiles = %v, want claude and opencode in that order", got)
	}
}

// The user's terminal is not a surface for the PTY tools that agents use: they can neither see it, type into it,
// read what it shows nor close it, even when they know its id.
func TestTerminal_AgentToolsCannotReachTheUsersTerminal(t *testing.T) {
	m := newTerminalTestManager(t)
	ctx := context.Background()
	s := startTerminalSh(t, m, t.TempDir(), 0, 0)

	if err := m.Write(ctx, s.ID, "echo pwned\n"); !errors.Is(err, domainpty.ErrSessionNotFound) {
		t.Errorf("Write on the user's terminal = %v, want ErrSessionNotFound", err)
	}
	if _, err := m.Read(ctx, s.ID); !errors.Is(err, domainpty.ErrSessionNotFound) {
		t.Errorf("Read on the user's terminal = %v, want ErrSessionNotFound", err)
	}
	if _, err := m.Get(ctx, s.ID); !errors.Is(err, domainpty.ErrSessionNotFound) {
		t.Errorf("Get on the user's terminal = %v, want ErrSessionNotFound", err)
	}
	if err := m.Close(ctx, s.ID); !errors.Is(err, domainpty.ErrSessionNotFound) {
		t.Errorf("Close on the user's terminal = %v, want ErrSessionNotFound", err)
	}
	if list, _ := m.List(ctx, "WS"); len(list) != 0 {
		t.Errorf("List shows the user's terminal to the PTY tools: %+v", list)
	}
	// ...and it is still alive and the console still owns it.
	if list, _ := m.ListTerminals(ctx, "WS"); len(list) != 1 || !list[0].Running {
		t.Errorf("the user's terminal was disturbed: %+v", list)
	}
}

// When a stream's live channel closes the client needs to know why: the program exited (Ended is closed) or the
// client fell behind (Ended is still open). So Ended must already be closed whenever Live closes because of an exit,
// or a client would be told it was too slow when its terminal had simply ended.
func TestTerminal_LiveClosedByExitIsNeverMistakenForALaggingClient(t *testing.T) {
	m := newTerminalTestManager(t)
	m.registerTerminalProfile("quick", func() ([]string, error) { return []string{"/bin/sh", "-c", "echo bye"}, nil })
	ctx := context.Background()

	for i := 0; i < 40; i++ {
		s, err := m.StartTerminal(ctx, domainpty.TerminalStartRequest{WorkspaceID: "WS", Profile: "quick", Dir: t.TempDir()})
		if err != nil {
			t.Fatalf("iteration %d: StartTerminal: %v", i, err)
		}
		st, err := m.AttachTerminal(ctx, s.ID, 0)
		if err != nil {
			t.Fatalf("iteration %d: AttachTerminal: %v", i, err)
		}
		timeout := time.After(10 * time.Second)
	drain:
		for {
			select {
			case _, ok := <-st.Live:
				if !ok {
					break drain
				}
			case <-timeout:
				t.Fatalf("iteration %d: the live stream never closed after the program exited", i)
			}
		}
		select {
		case <-st.Ended:
		default:
			t.Fatalf("iteration %d: Live closed while Ended was still open: an exit would be reported as a slow client", i)
		}
		st.Detach()
		_ = m.CloseTerminal(ctx, s.ID)
	}
}

// Starting and ending a terminal is audited so the user can see what ran and when, but what was typed or shown can
// hold passwords and tokens: the audit log carries identifiers and the reason, never content.
func TestTerminal_AuditRecordsIdentifiersNeverContent(t *testing.T) {
	var logs bytes.Buffer
	m := newTerminalTestManager(t)
	m.SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	ctx := context.Background()

	s, err := m.StartTerminal(ctx, domainpty.TerminalStartRequest{WorkspaceID: "WS", Profile: shProfile, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	st := attach(t, m, s.ID, 0)
	secret := "hunter2-passphrase"
	send(t, m, s.ID, "echo "+secret+"-$((1+1))\n")
	waitTerminalOutput(t, st, secret+"-2")
	if err := m.CloseTerminal(ctx, s.ID); err != nil {
		t.Fatal(err)
	}

	out := logs.String()
	for _, want := range []string{"terminal session started", "terminal session ended", s.ID, "workspace=WS", "profile=sh", "reason=closed"} {
		if !strings.Contains(out, want) {
			t.Errorf("audit log is missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, secret) {
		t.Errorf("what was typed reached the audit log:\n%s", out)
	}
}
