package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

// client talks to ukar-core over its loopback HTTP tool surface.
type client struct {
	base      string
	token     string
	workspace string
	hc        *http.Client
}

// newClient builds a client from the environment. UKAR_ADDR defaults to the
// loopback core; UKAR_API_TOKEN and UKAR_WORKSPACE_ID are optional.
func newClient() *client {
	addr := os.Getenv("UKAR_ADDR")
	if addr == "" {
		addr = "127.0.0.1:6583"
	}
	base := addr
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		base = "http://" + base
	}
	return &client{
		base:      strings.TrimRight(base, "/"),
		token:     os.Getenv("UKAR_API_TOKEN"),
		workspace: os.Getenv("UKAR_WORKSPACE_ID"),
		hc:        &http.Client{Timeout: 30 * time.Second},
	}
}

// ensureWorkspace resolves the workspace to scope requests to, using the
// precedence: explicit (--workspace/UKAR_WORKSPACE_ID, already in c.workspace) >
// server-side cwd resolution (workspace.resolve-path, longest-dir-prefix) >
// error. It never silently falls back to the core's boot-default workspace,
// which would make cross-workspace runbooks 404 confusingly.
func (c *client) ensureWorkspace(ctx context.Context) error {
	if c.workspace != "" {
		return nil
	}
	cwd, err := os.Getwd()
	if err == nil {
		var resp struct {
			DisambiguationRequired bool `json:"disambiguation_required"`
			Workspace              *struct {
				ID string `json:"ID"`
			} `json:"workspace"`
		}
		if err := c.call(ctx, "workspace.resolve-path", map[string]any{"path": cwd}, &resp); err == nil {
			if !resp.DisambiguationRequired && resp.Workspace != nil && resp.Workspace.ID != "" {
				c.workspace = resp.Workspace.ID
				return nil
			}
		}
	}
	return fmt.Errorf("workspace not identified for %q. Use --workspace <id>, set UKAR_WORKSPACE_ID=<id>, or run inside a registered workspace directory", cwd)
}

// call POSTs a JSON request to a tool and decodes the JSON response into out.
func (c *client) call(ctx context.Context, tool string, req, out any) error {
	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("marshal %s: %w", tool, err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/tools/"+tool, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build %s: %w", tool, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.workspace != "" {
		httpReq.Header.Set("X-Ukar-Workspace", c.workspace)
	}
	resp, err := c.hc.Do(httpReq)
	if err != nil {
		return fmt.Errorf("%s: %w", tool, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s: HTTP %d: %s", tool, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode %s: %w", tool, err)
		}
	}
	return nil
}

// callRaw POSTs a raw JSON body to a tool and returns the raw response body.
// If the server returns 405 Method Not Allowed, retries once as GET with flat
// JSON keys encoded as query parameters (for GET-only endpoints).
func (c *client) callRaw(ctx context.Context, tool string, jsonBody []byte) ([]byte, error) {
	if len(jsonBody) == 0 {
		jsonBody = []byte("{}")
	}
	raw, status, err := c.doToolReq(ctx, http.MethodPost, c.base+"/tools/"+tool, jsonBody)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", tool, err)
	}
	if status == http.StatusMethodNotAllowed {
		target := c.base + "/tools/" + tool
		if q := flatJSONQuery(jsonBody); q != "" {
			target += "?" + q
		}
		raw, status, err = c.doToolReq(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", tool, err)
		}
	}
	if status >= 300 {
		return raw, fmt.Errorf("%s: HTTP %d", tool, status)
	}
	return raw, nil
}

func (c *client) doToolReq(ctx context.Context, method, target string, body []byte) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, 0, err
	}
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.workspace != "" {
		httpReq.Header.Set("X-Ukar-Workspace", c.workspace)
	}
	resp, err := c.hc.Do(httpReq)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return raw, resp.StatusCode, nil
}

func flatJSONQuery(jsonBody []byte) string {
	var m map[string]any
	if err := json.Unmarshal(jsonBody, &m); err != nil || len(m) == 0 {
		return ""
	}
	vals := url.Values{}
	for k, v := range m {
		switch tv := v.(type) {
		case string:
			vals.Set(k, tv)
		case bool:
			vals.Set(k, strconv.FormatBool(tv))
		case float64:
			vals.Set(k, strconv.FormatFloat(tv, 'f', -1, 64))
		}
	}
	return vals.Encode()
}

// showRunbook fetches a single runbook by id.
func (c *client) showRunbook(ctx context.Context, id string) (runbook.Runbook, error) {
	var rb runbook.Runbook
	err := c.call(ctx, "runbook.show", map[string]any{"id": id}, &rb)
	return rb, err
}

// listRunbooks returns active runbooks.
func (c *client) listRunbooks(ctx context.Context) ([]runbook.Runbook, error) {
	var resp struct {
		Runbooks []runbook.Runbook `json:"runbooks"`
	}
	err := c.call(ctx, "runbook.list", map[string]any{"active_only": true}, &resp)
	return resp.Runbooks, err
}

// listAllRunbooks returns all runbooks (including inactive) — used by the TUI.
func (c *client) listAllRunbooks(ctx context.Context) ([]runbook.Runbook, error) {
	var resp struct {
		Runbooks []runbook.Runbook `json:"runbooks"`
	}
	err := c.call(ctx, "runbook.list", map[string]any{"active_only": false}, &resp)
	return resp.Runbooks, err
}

// deactivateRunbook soft-deletes a runbook (reversible).
func (c *client) deactivateRunbook(ctx context.Context, id string) error {
	return c.call(ctx, "runbook.deactivate", map[string]any{"id": id}, nil)
}

// deleteRunbook physically removes a runbook (hard).
func (c *client) deleteRunbook(ctx context.Context, id string) error {
	return c.call(ctx, "runbook.delete", map[string]any{"id": id}, nil)
}

// registerRunbookRaw upserts a runbook from a raw JSON body (used by TUI edit).
func (c *client) registerRunbookRaw(ctx context.Context, jsonBody []byte) error {
	_, err := c.callRaw(ctx, "runbook.register", jsonBody)
	return err
}

// recordRun posts an execution audit record.
func (c *client) recordRun(ctx context.Context, rec runbook.RunRecord) error {
	return c.call(ctx, "runbook.run-record", rec, nil)
}

// --- core bash-async (used by coreRunner) ---

func (c *client) bashSubmit(ctx context.Context, command string) (string, error) {
	var resp struct {
		JobID string `json:"job_id"`
	}
	err := c.call(ctx, "workspace.bash-async", map[string]any{"command": command}, &resp)
	return resp.JobID, err
}

type bashStatus struct {
	Status   string `json:"status"`
	ExitCode int    `json:"exit_code"`
}

func (c *client) bashStatus(ctx context.Context, jobID string) (bashStatus, error) {
	var st bashStatus
	err := c.call(ctx, "workspace.bash-status", map[string]any{"job_id": jobID}, &st)
	return st, err
}

func (c *client) bashOutput(ctx context.Context, jobID string) ([]string, error) {
	var resp struct {
		Lines []string `json:"lines"`
	}
	err := c.call(ctx, "workspace.bash-output", map[string]any{"job_id": jobID, "lines": 1000}, &resp)
	return resp.Lines, err
}
