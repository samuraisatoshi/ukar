package opencodeserve

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// InterruptSession aborts a running session (POST /api/session/{id}/interrupt;
// answer {"interrupted": bool}, no data envelope; 404 = not running). Contract note.
func (c *Client) InterruptSession(ctx context.Context, sessionID string) (bool, error) {
	if sessionID == "" {
		return false, errors.New("opencodeserve: sessionID is required")
	}
	path := "/api/session/" + url.PathEscape(sessionID) + "/interrupt"
	var out struct {
		Interrupted *bool `json:"interrupted"`
	}
	err := c.call(ctx, http.MethodPost, path, nil, http.StatusOK, &out)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if out.Interrupted == nil {
		return false, c.contractErr(http.MethodPost, path, "answer has no interrupted field")
	}
	return *out.Interrupted, nil
}

// SessionSummary is the part of one listed session this client reads.
type SessionSummary struct {
	ID        string
	Title     string
	Directory string
}

// ListSessions lists the sessions that match search (GET /api/session). search
// matches a part of the title: compare titles exactly. directory narrows the list.
func (c *Client) ListSessions(ctx context.Context, search, directory string) ([]SessionSummary, error) {
	q := url.Values{}
	if search != "" {
		q.Set("search", search)
	}
	if directory != "" {
		q.Set("directory", directory)
	}
	path := "/api/session"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out struct {
		Data []struct {
			ID       string `json:"id"`
			Title    string `json:"title"`
			Location struct {
				Directory string `json:"directory"`
			} `json:"location"`
		} `json:"data"`
	}
	if err := c.call(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Data == nil {
		return nil, c.contractErr(http.MethodGet, path, "JSON answer has no data list")
	}
	list := make([]SessionSummary, 0, len(out.Data))
	for _, s := range out.Data {
		list = append(list, SessionSummary{ID: s.ID, Title: s.Title, Directory: s.Location.Directory})
	}
	return list, nil
}

// ErrNoRunServer means the run has no ready server; the caller must not start one.
var ErrNoRunServer = errors.New("opencodeserve: the run has no ready server")

// Client returns a Client for the ready server of runID. It never starts a
// server: a stopped or starting run gives ErrNoRunServer.
func (s *Supervisor) Client(runID string) (*Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	slot, ok := s.servers[runID]
	if !ok || !slot.ready || slot.proc == nil || isExited(slot.proc) {
		return nil, fmt.Errorf("%w (run %q)", ErrNoRunServer, runID)
	}
	return NewClient(slot.port, slot.password, slot.version), nil
}
