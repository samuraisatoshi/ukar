package swarmapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// StartOptions carries the optional session part of a worker start. An empty
// Prompt keeps the old start: server and worktree only, no session.
type StartOptions struct {
	Prompt      string
	ProviderID  string
	ModelID     string
	Runtime     swarm.RuntimeKind
	Pool        swarm.PoolKind
	Sandbox     string
	MaxTurns    int
	WorkspaceID string
	Env         map[string]string
}

// StartResult carries the provisioned worktree metadata returned by swarm.start (ADR-016).
type StartResult struct {
	WorkerID     string
	RunID        string
	WorkspaceID  string
	Branch       string
	WorktreePath string
	Runtime      swarm.RuntimeKind
	SessionID    string
}

// SessionTag names the session of one worker so a lost create answer can be
// found again on the run server.
type SessionTag struct {
	RunID    string
	WorkerID string
}

// Title is the session title that holds the tag.
func (t SessionTag) Title() string { return "ukar:" + t.RunID + ":" + t.WorkerID }

// OpenSessionRequest is the input of WorkerSessions.Create.
type OpenSessionRequest struct {
	Tag        SessionTag
	Directory  string
	ProviderID string
	ModelID    string
	Runtime    swarm.RuntimeKind
	Sandbox    string
	MaxTurns   int
	Env        map[string]string
}

// Session outcomes, as the v2.3.0 server reports them.
const (
	OutcomeSucceeded   = "succeeded"
	OutcomeFailed      = "failed"
	OutcomeInterrupted = "interrupted"
)

// SessionEnd is how the run of a worker session ended.
type SessionEnd struct {
	Outcome    string
	ErrType    string
	ErrMessage string
}

// ErrSessionAnswerLost marks a call whose answer did not arrive: the server may
// have done the work. The caller must reconcile by the session tag.
var ErrSessionAnswerLost = errors.New("swarm: the session server answer was lost")

// ErrWorkerBusy means the worker still starts, or another caller already ends
// it. The worker gets exactly one terminal event, from that other caller.
var ErrWorkerBusy = errors.New("swarm: the worker is starting or already ending")

// LostAnswerError wraps the transport error of a call whose answer was lost.
type LostAnswerError struct {
	Op  string
	Err error
}

func (e *LostAnswerError) Error() string {
	return fmt.Sprintf("%s: %v (%v)", e.Op, ErrSessionAnswerLost, e.Err)
}

func (e *LostAnswerError) Unwrap() []error { return []error{ErrSessionAnswerLost, e.Err} }

// WorkerSessions is the port to the session server of a run (worker = session).
// Every call names the run; the adapter never starts a server.
type WorkerSessions interface {
	// Create makes the session in the worker directory with the tag title.
	Create(ctx context.Context, req OpenSessionRequest) (sessionID string, err error)
	// Prompt sends the prompt and returns the creation time (ms) of the prompt.
	Prompt(ctx context.Context, runID, sessionID, text string) (promptMs int64, err error)
	// Await blocks until the run that the prompt started has ended.
	Await(ctx context.Context, runID, sessionID string, promptMs int64) (SessionEnd, error)
	// Abort stops a running session. A session that does not run is not an error.
	Abort(ctx context.Context, runID, sessionID string) error
	// Delete removes the session. An unknown session is not an error.
	Delete(ctx context.Context, runID, sessionID string) error
	// Find returns the ids of the sessions whose title is exactly the tag title.
	Find(ctx context.Context, runID string, tag SessionTag) ([]string, error)
}
