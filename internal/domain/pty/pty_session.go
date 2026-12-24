package pty

import (
	"context"
	"errors"
	"time"
)

// BrokerPublishFn streams sanitized output chunks to a named broker channel.
type BrokerPublishFn func(channel, data string)

// PtySessionResult holds the outcome of a PTY execution.
type PtySessionResult struct {
	ExitCode     int
	OutputSha256 string
	DurationMs   int64
	// FilePath is the absolute path to the file where stdout+stderr were captured.
	FilePath  string
	Lines     int
	SizeBytes int64
	// DiagnosticExcerpt carries the tail of output on non-zero exit codes.
	DiagnosticExcerpt *string
	// Analysis is set by WorkspaceBashUseCases when Analyze=true and SizeBytes <= 8192.
	Analysis *string
	// Truncated is set when Analyze=true but SizeBytes > 8192 — analysis was skipped.
	Truncated *string
}


// PtyRunnerPort is the domain port for PTY command execution.
type PtyRunnerPort interface {
	Run(ctx context.Context, input *WorkspaceBashInput, publish BrokerPublishFn) (*PtySessionResult, error)
}

// ── Interactive PTY Sessions ──────────────────────────────────────────────────

// ErrSessionNotFound is returned when no session matches the requested ID.
var ErrSessionNotFound = errors.New("pty: session not found")

// SessionStatus represents the lifecycle state of an interactive PTY session.
type SessionStatus string

const (
	SessionStatusRunning SessionStatus = "running"
	SessionStatusClosed  SessionStatus = "closed"
)

// AllowedCommands is the OWASP A01 allowlist for interactive PTY sessions.
// Only known safe shells and interpreters may be spawned.
var AllowedCommands = map[string]struct{}{
	"sh": {}, "bash": {}, "zsh": {}, "python3": {}, "node": {},
}

// DefaultSessionTTL is the fallback TTL when neither env var nor per-session
// ttl_minutes is provided. 120 min covers long deploy workflows (80-120 min).
const DefaultSessionTTL = 120 * time.Minute

// PTYSession is the domain entity representing an interactive terminal session.
type PTYSession struct {
	ID             string
	WorkspaceID    string
	Command        string
	Status         SessionStatus
	CreatedAt      time.Time
	Context        string        // human description of what this session does
	ExpectedResult string        // expected output description (used for Ollama summarization)
	TTL            time.Duration // effective TTL; set at Start time, honoured by reaper
}

// PTYReadResult is returned by pty.session-read when summarize=true.
type PTYReadResult struct {
	Raw     string `json:"raw"`
	Summary string `json:"summary,omitempty"`
	Verdict string `json:"verdict,omitempty"` // ok | warn | error
}

// PTYSummarizerPort summarizes PTY output using a local LLM.
type PTYSummarizerPort interface {
	Summarize(ctx context.Context, raw, sessionContext, expectedResult string) (*PTYReadResult, error)
}

// SessionManagerPort is the domain port for interactive PTY session lifecycle.
type SessionManagerPort interface {
	// Start spawns a new interactive PTY session and returns its UUID.
	// ttl overrides the global default when > 0; pass 0 to use the default.
	// sessionContext and expectedResult are stored for later summarization.
	// Returns an error if command is not in AllowedCommands.
	Start(ctx context.Context, workspaceID, command, sessionContext, expectedResult string, ttl time.Duration) (sessionID string, err error)

	// Write sends data to the running session's stdin.
	Write(ctx context.Context, sessionID, data string) error
	// Read drains buffered output from the session (non-blocking, up to 64 KiB).
	Read(ctx context.Context, sessionID string) (string, error)
	// Get returns the metadata for a session without draining output.
	Get(ctx context.Context, sessionID string) (*PTYSession, error)
	// Close terminates the session and releases its resources.
	Close(ctx context.Context, sessionID string) error
	// List returns all sessions for the given workspace (all if workspaceID is "").
	List(ctx context.Context, workspaceID string) ([]PTYSession, error)
}
