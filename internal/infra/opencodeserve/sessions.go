package opencodeserve

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Permission is one rule of the permission set a session starts with. The
// caller decides the policy; the client has no default.
type Permission struct {
	Action   string `json:"action"`
	Resource string `json:"resource"`
	Effect   string `json:"effect"`
}

// CreateSessionRequest is the input of CreateSession. Directory is required:
// it must be the worker's own worktree, never the server's directory.
type CreateSessionRequest struct {
	Directory   string
	ProviderID  string
	ModelID     string
	Title       string
	Permissions []Permission
}

type createSessionBody struct {
	Title       string        `json:"title,omitempty"`
	Location    locationBody  `json:"location"`
	Model       *modelRefBody `json:"model,omitempty"`
	Permissions []Permission  `json:"permissions,omitempty"`
}

type locationBody struct {
	Directory string `json:"directory"`
}

type modelRefBody struct {
	ID         string `json:"id"`
	ProviderID string `json:"providerID"`
}

// CreateSession creates a session (POST /api/session) and returns its id.
// The server does not check the model at create time; a model with no route
// fails later, when the first prompt runs (see AwaitFinished).
func (c *Client) CreateSession(ctx context.Context, req CreateSessionRequest) (string, error) {
	if req.Directory == "" {
		return "", errors.New("opencodeserve: create session: directory is required")
	}
	body := createSessionBody{Title: req.Title, Location: locationBody{Directory: req.Directory}, Permissions: req.Permissions}
	if req.ModelID != "" || req.ProviderID != "" {
		if req.ModelID == "" || req.ProviderID == "" {
			return "", errors.New("opencodeserve: create session: model id and provider id go together")
		}
		body.Model = &modelRefBody{ID: req.ModelID, ProviderID: req.ProviderID}
	}
	var out struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	const path = "/api/session"
	if err := c.call(ctx, http.MethodPost, path, body, http.StatusOK, &out); err != nil {
		return "", err
	}
	if !strings.HasPrefix(out.Data.ID, "ses") {
		return "", c.contractErr(http.MethodPost, path, fmt.Sprintf("answer has no session id starting with ses (got %q)", out.Data.ID))
	}
	return out.Data.ID, nil
}

// PromptReceipt describes the user message the server admitted. CreatedMs is
// the reference time for AwaitFinished.
type PromptReceipt struct {
	MessageID string
	CreatedMs int64
}

// SendPrompt admits one prompt (POST /api/session/{id}/prompt). The call
// returns when the server accepted the input, not when the model ends. A model
// failure shows later, in AwaitFinished.
func (c *Client) SendPrompt(ctx context.Context, sessionID, text string) (PromptReceipt, error) {
	if sessionID == "" {
		return PromptReceipt{}, errors.New("opencodeserve: sessionID is required")
	}
	path := "/api/session/" + url.PathEscape(sessionID) + "/prompt"
	var out struct {
		Data struct {
			ID   string `json:"id"`
			Time struct {
				Created int64 `json:"created"`
			} `json:"time"`
		} `json:"data"`
	}
	if err := c.call(ctx, http.MethodPost, path, map[string]string{"text": text}, http.StatusOK, &out); err != nil {
		return PromptReceipt{}, err
	}
	if out.Data.ID == "" || out.Data.Time.Created == 0 {
		return PromptReceipt{}, c.contractErr(http.MethodPost, path, "answer has no message id or creation time")
	}
	return PromptReceipt{MessageID: out.Data.ID, CreatedMs: out.Data.Time.Created}, nil
}

// ActiveSessions lists the sessions whose agent loop runs now
// (GET /api/session/active). The map value is the state, `running`. A session
// that is absent is not running.
func (c *Client) ActiveSessions(ctx context.Context) (map[string]string, error) {
	var out struct {
		Data map[string]struct {
			Type string `json:"type"`
		} `json:"data"`
	}
	const path = "/api/session/active"
	if err := c.call(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Data == nil {
		return nil, c.contractErr(http.MethodGet, path, "JSON answer has no data object")
	}
	active := make(map[string]string, len(out.Data))
	for id, s := range out.Data {
		active[id] = s.Type
	}
	return active, nil
}

// SessionInfo is the part of GET /api/session/{id} this client reads. IdleMs is
// nil until a run of the session has ended.
type SessionInfo struct {
	ID      string
	Outcome string
	IdleMs  *int64
}

// Session reads one session (GET /api/session/{id}).
func (c *Client) Session(ctx context.Context, sessionID string) (SessionInfo, error) {
	if sessionID == "" {
		return SessionInfo{}, errors.New("opencodeserve: sessionID is required")
	}
	path := "/api/session/" + url.PathEscape(sessionID)
	var out struct {
		Data struct {
			ID      string `json:"id"`
			Outcome string `json:"outcome"`
			Time    struct {
				Idle *int64 `json:"idle"`
			} `json:"time"`
		} `json:"data"`
	}
	if err := c.call(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return SessionInfo{}, err
	}
	if out.Data.ID == "" {
		return SessionInfo{}, c.contractErr(http.MethodGet, path, "answer has no session id")
	}
	return SessionInfo{ID: out.Data.ID, Outcome: out.Data.Outcome, IdleMs: out.Data.Time.Idle}, nil
}

// Result is how one run of a session ended. ErrType and ErrMessage are set
// only when Outcome is `failed`.
type Result struct {
	Outcome    string
	ErrType    string
	ErrMessage string
}

// AwaitFinished blocks until the run started by the prompt with creation time
// sinceMs has ended, polling every interval. The run has ended when the session
// is absent from the active list AND its idle time is not older than sinceMs.
// The second test closes the race before the loop starts: an idle time from an
// earlier run is older than sinceMs. For a failed run it reads the newest
// message to return the error the server recorded.
func (c *Client) AwaitFinished(ctx context.Context, sessionID string, sinceMs int64, interval time.Duration) (Result, error) {
	for {
		res, done, err := c.PollFinished(ctx, sessionID, sinceMs)
		if err != nil || done {
			return res, err
		}
		select {
		case <-ctx.Done():
			return Result{}, fmt.Errorf("opencodeserve: waiting for session %s to finish (server %s): %w", sessionID, versionLabel(c.version), ctx.Err())
		case <-time.After(interval):
		}
	}
}

// PollFinished is one poll of the end rule of AwaitFinished. done is false
// while the run goes on.
func (c *Client) PollFinished(ctx context.Context, sessionID string, sinceMs int64) (Result, bool, error) {
	active, err := c.ActiveSessions(ctx)
	if err != nil {
		return Result{}, false, err
	}
	if _, running := active[sessionID]; running {
		return Result{}, false, nil
	}
	info, err := c.Session(ctx, sessionID)
	if err != nil {
		return Result{}, false, err
	}
	if info.IdleMs == nil || *info.IdleMs < sinceMs {
		return Result{}, false, nil
	}
	res, err := c.resultOf(ctx, sessionID, info)
	return res, err == nil, err
}

func (c *Client) resultOf(ctx context.Context, sessionID string, info SessionInfo) (Result, error) {
	res := Result{Outcome: info.Outcome}
	if info.Outcome != "failed" {
		return res, nil
	}
	path := "/api/session/" + url.PathEscape(sessionID) + "/message?order=desc&limit=1"
	var out struct {
		Data []struct {
			Type  string `json:"type"`
			Error *struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		} `json:"data"`
	}
	if err := c.call(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return Result{}, err
	}
	if len(out.Data) == 0 || out.Data[0].Type != "idle" || out.Data[0].Error == nil {
		return Result{}, c.contractErr(http.MethodGet, path, "outcome is failed but the newest message is not an idle message with an error")
	}
	res.ErrType, res.ErrMessage = out.Data[0].Error.Type, out.Data[0].Error.Message
	return res, nil
}

// DeleteSession deletes a session and its child sessions
// (DELETE /api/session/{id}, 204). Idempotent: an unknown or already deleted
// session (404 SessionNotFoundError) is success.
func (c *Client) DeleteSession(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return errors.New("opencodeserve: sessionID is required")
	}
	err := c.call(ctx, http.MethodDelete, "/api/session/"+url.PathEscape(sessionID), nil, http.StatusNoContent, nil)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
		return nil
	}
	return err
}
