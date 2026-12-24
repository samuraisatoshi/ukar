package pty

import (
	"context"
	"errors"
	"time"
)

// TerminalProfile names a program the console may run in a terminal session. The set is closed: the console
// never passes a command line, only a profile, so the program and its arguments are fixed by the core.
type TerminalProfile string

const (
	TerminalClaudeCode TerminalProfile = "claude"
	TerminalOpenCode   TerminalProfile = "opencode"
)

var (
	// ErrTerminalProfileUnknown means the profile is not one the core can launch.
	ErrTerminalProfileUnknown = errors.New("pty: unknown terminal profile")
	// ErrTerminalUnsupported means terminals are not available on this operating system.
	ErrTerminalUnsupported = errors.New("pty: terminals are not supported on this platform")
	// ErrTerminalLimit means the number of running terminal sessions reached the configured maximum.
	ErrTerminalLimit = errors.New("pty: terminal session limit reached")
	// ErrTerminalDir means the working directory is not an existing absolute directory.
	ErrTerminalDir = errors.New("pty: terminal directory is not an existing absolute directory")
)

// TerminalStartRequest asks for a new terminal session.
type TerminalStartRequest struct {
	WorkspaceID string
	Profile     TerminalProfile
	// Dir is the workspace directory the program starts in. The caller resolves it from the workspace registry;
	// it never comes from the browser.
	Dir string
	// Rows and Cols are the initial window size; zero means the default (24 x 80).
	Rows, Cols uint16
}

// TerminalSession describes one terminal session.
type TerminalSession struct {
	ID           string
	WorkspaceID  string
	Profile      TerminalProfile
	Rows, Cols   uint16
	CreatedAt    time.Time
	LastActivity time.Time
	// Running is false once the program has exited; the session stays listed until it is closed or reaped.
	Running bool
}

// OutputChunk is a piece of terminal output. Offset is the absolute position of Data[0] in the session's output,
// counted in bytes since the session started, so a client can resume exactly where it stopped.
type OutputChunk struct {
	Offset int64
	Data   []byte
}

// TerminalStream is one attachment to a session's output.
type TerminalStream struct {
	// Replay is the retained scrollback from ReplayFrom; a client writes it to its emulator before Live.
	Replay     []byte
	ReplayFrom int64
	// Truncated is true when older output that the client asked for was already dropped from the scrollback.
	Truncated bool
	// Live delivers output after Replay, in order and without gaps. It is closed when the session ends or when
	// the client reads too slowly; a client that sees it close reattaches from the offset it last received.
	Live <-chan OutputChunk
	// Ended is closed when the program has exited.
	Ended <-chan struct{}
	// Detach releases the attachment. Safe to call more than once.
	Detach func()
}

// TerminalPort is the console-facing side of the PTY session manager. Every method works only on sessions that
// were started as terminals; any other id (for example a session an agent opened through the PTY tools) is
// reported as ErrSessionNotFound.
type TerminalPort interface {
	StartTerminal(ctx context.Context, req TerminalStartRequest) (TerminalSession, error)
	ListTerminals(ctx context.Context, workspaceID string) ([]TerminalSession, error)
	// TerminalInput writes raw bytes (keystrokes, pasted text) to the program.
	TerminalInput(ctx context.Context, id string, data []byte) error
	ResizeTerminal(ctx context.Context, id string, rows, cols uint16) error
	// AttachTerminal replays the scrollback from offset from and then streams live output.
	AttachTerminal(ctx context.Context, id string, from int64) (*TerminalStream, error)
	CloseTerminal(ctx context.Context, id string) error
	// TerminalProfiles lists the profiles this core can launch.
	TerminalProfiles() []TerminalProfile
}
