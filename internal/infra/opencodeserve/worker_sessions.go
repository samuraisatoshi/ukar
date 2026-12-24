package opencodeserve

import (
	"context"
	"errors"
	"fmt"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
)

// runClients gives the client of the ready server of a run, and never starts
// one. *Supervisor satisfies it.
type runClients interface {
	Client(runID string) (*Client, error)
}

// WorkerSessions adapts the v2.3.0 Client to the swarmapp.WorkerSessions port:
// one session per worker inside the shared server of its run.
type WorkerSessions struct {
	clients         runClients
	poll            time.Duration
	pollRetry       time.Duration
	maxPollFailures int
}

const (
	// maxPollFailures is how many failed end polls in a row fail the worker.
	maxPollFailures = 5
	// pollRetryBackoff is the wait after a failed end poll.
	pollRetryBackoff = 500 * time.Millisecond
)

// NewWorkerSessions wires the adapter. poll is the interval of the active list
// poll that detects the end of a session run.
func NewWorkerSessions(clients runClients, poll time.Duration) *WorkerSessions {
	return &WorkerSessions{clients: clients, poll: poll, pollRetry: pollRetryBackoff, maxPollFailures: maxPollFailures}
}

var _ swarmapp.WorkerSessions = (*WorkerSessions)(nil)

// classify: an error answer of the server is a rejection; any other failure
// (transport, timeout, off-contract answer) is a lost answer.
func classify(op string, err error) error {
	if err == nil {
		return nil
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) || errors.Is(err, ErrUnauthorized) {
		return fmt.Errorf("%s: %w", op, err)
	}
	return &swarmapp.LostAnswerError{Op: op, Err: err}
}

// Create makes the session in the worker directory with the tag title.
func (w *WorkerSessions) Create(ctx context.Context, req swarmapp.OpenSessionRequest) (string, error) {
	c, err := w.clients.Client(req.Tag.RunID)
	if err != nil {
		return "", fmt.Errorf("opencodeserve: create session %q: %w", req.Tag.Title(), err)
	}
	id, err := c.CreateSession(ctx, CreateSessionRequest{
		Directory: req.Directory, ProviderID: req.ProviderID, ModelID: req.ModelID, Title: req.Tag.Title(),
	})
	return id, classify("opencodeserve: create session "+req.Tag.Title(), err)
}

// Prompt sends the prompt and returns the creation time of the prompt message.
func (w *WorkerSessions) Prompt(ctx context.Context, runID, sessionID, text string) (int64, error) {
	c, err := w.clients.Client(runID)
	if err != nil {
		return 0, fmt.Errorf("opencodeserve: prompt session %s: %w", sessionID, err)
	}
	receipt, err := c.SendPrompt(ctx, sessionID, text)
	if err != nil {
		return 0, classify("opencodeserve: prompt session "+sessionID, err)
	}
	return receipt.CreatedMs, nil
}

// Await blocks until the run of the prompt has ended (end rule of the contract
// note). Transient poll errors are retried; maxPollFailures in a row fail it.
func (w *WorkerSessions) Await(ctx context.Context, runID, sessionID string, promptMs int64) (swarmapp.SessionEnd, error) {
	c, err := w.clients.Client(runID)
	if err != nil {
		return swarmapp.SessionEnd{}, fmt.Errorf("opencodeserve: await session %s: %w", sessionID, err)
	}
	failures := 0
	for {
		res, done, err := c.PollFinished(ctx, sessionID, promptMs)
		wait := w.poll
		switch {
		case err == nil && done:
			return swarmapp.SessionEnd{Outcome: res.Outcome, ErrType: res.ErrType, ErrMessage: res.ErrMessage}, nil
		case err == nil:
			failures = 0
		case ctx.Err() != nil || !transientPollError(err):
			return swarmapp.SessionEnd{}, fmt.Errorf("opencodeserve: await session %s: %w", sessionID, err)
		default:
			failures++
			if failures >= w.maxPollFailures {
				return swarmapp.SessionEnd{}, fmt.Errorf("opencodeserve: await session %s: %d polls in a row failed, last: %w", sessionID, failures, err)
			}
			wait = w.pollRetry
		}
		select {
		case <-ctx.Done():
			return swarmapp.SessionEnd{}, fmt.Errorf("opencodeserve: await session %s: %w", sessionID, ctx.Err())
		case <-time.After(wait):
		}
	}
}

// transientPollError: a 5xx answer, a transport error or an off-contract
// answer may pass; a 4xx answer (session gone, bad password) will not.
func transientPollError(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status >= 500
	}
	return !errors.Is(err, ErrUnauthorized)
}

// Abort interrupts the session. An idle or unknown session is not an error.
func (w *WorkerSessions) Abort(ctx context.Context, runID, sessionID string) error {
	c, err := w.clients.Client(runID)
	if err != nil {
		return fmt.Errorf("opencodeserve: abort session %s: %w", sessionID, err)
	}
	_, err = c.InterruptSession(ctx, sessionID)
	return err
}

// Delete removes the session. An unknown session is not an error.
func (w *WorkerSessions) Delete(ctx context.Context, runID, sessionID string) error {
	c, err := w.clients.Client(runID)
	if err != nil {
		return fmt.Errorf("opencodeserve: delete session %s: %w", sessionID, err)
	}
	return c.DeleteSession(ctx, sessionID)
}

// Find lists the sessions of the run server and keeps the exact tag title: the
// server search matches a part of the title (ukar:r:w1 also matches ukar:r:w10).
func (w *WorkerSessions) Find(ctx context.Context, runID string, tag swarmapp.SessionTag) ([]string, error) {
	c, err := w.clients.Client(runID)
	if err != nil {
		return nil, fmt.Errorf("opencodeserve: find session %q: %w", tag.Title(), err)
	}
	list, err := c.ListSessions(ctx, tag.Title(), "")
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, s := range list {
		if s.Title == tag.Title() {
			ids = append(ids, s.ID)
		}
	}
	return ids, nil
}
