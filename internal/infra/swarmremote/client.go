// Package swarmremote integrates Grok Cloud agents and declarative automations
// into the swarm worker lifecycle with isolated branches and atomic token revocation.
package swarmremote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
)

// DispatchRequest describes one asynchronous cloud agent launch.
type DispatchRequest struct {
	Title   string
	Branch  string
	Prompt  string
	Model   string
	Dir     string
	Env     map[string]string
}

// CloudAgentStatus captures the remote agent lifecycle state and optional PR link.
type CloudAgentStatus struct {
	ID      string `json:"id"`
	Title   string `json:"title,omitempty"`
	State   string `json:"state"`
	PRURL   string `json:"pr_url,omitempty"`
	ErrType string `json:"err_type,omitempty"`
	Message string `json:"message,omitempty"`
}

// CloudClient abstracts Grok Cloud CLI/API calls for testability.
type CloudClient interface {
	Dispatch(ctx context.Context, req DispatchRequest) (sessionID string, err error)
	Status(ctx context.Context, sessionID string) (CloudAgentStatus, error)
	Transcript(ctx context.Context, sessionID string) ([]string, error)
	Abort(ctx context.Context, sessionID string) error
	List(ctx context.Context) ([]CloudAgentStatus, error)
}

// CommandRunner executes a CLI command and returns combined stdout bytes.
type CommandRunner func(ctx context.Context, binary string, args []string, dir string, env map[string]string) ([]byte, error)

// GrokCloudCLIClient wraps `grok cloud` subcommands.
type GrokCloudCLIClient struct {
	binary string
	run    CommandRunner
}

var _ CloudClient = (*GrokCloudCLIClient)(nil)

// NewGrokCloudCLIClient creates a GrokCloudCLIClient (binary defaults to "grok").
func NewGrokCloudCLIClient(binary string, run CommandRunner) *GrokCloudCLIClient {
	if strings.TrimSpace(binary) == "" {
		binary = "grok"
	}
	if run == nil {
		run = defaultCommandRunner
	}
	return &GrokCloudCLIClient{binary: binary, run: run}
}

func (c *GrokCloudCLIClient) Dispatch(ctx context.Context, req DispatchRequest) (string, error) {
	args := []string{"cloud", "send", "--message", req.Prompt, "--push", "--format", "json"}
	if strings.TrimSpace(req.Model) != "" {
		args = append(args, "--model", strings.TrimSpace(req.Model))
	}
	out, err := c.run(ctx, c.binary, args, req.Dir, req.Env)
	if err != nil {
		if isLostCloudTransport(err) {
			return "", &swarmapp.LostAnswerError{Op: "grok.cloud.send", Err: err}
		}
		return "", fmt.Errorf("swarmremote: dispatch failed: %w", err)
	}
	var parsed struct {
		ID        string `json:"id"`
		SessionID string `json:"session_id"`
	}
	if jerr := json.Unmarshal(out, &parsed); jerr != nil {
		return "", &swarmapp.LostAnswerError{Op: "grok.cloud.send", Err: jerr}
	}
	id := strings.TrimSpace(parsed.ID)
	if id == "" {
		id = strings.TrimSpace(parsed.SessionID)
	}
	if id == "" {
		return "", &swarmapp.LostAnswerError{Op: "grok.cloud.send", Err: errors.New("empty cloud agent id")}
	}
	return id, nil
}

func (c *GrokCloudCLIClient) Status(ctx context.Context, sessionID string) (CloudAgentStatus, error) {
	out, err := c.run(ctx, c.binary, []string{"cloud", "get", sessionID, "--format", "json"}, "", nil)
	if err != nil {
		return CloudAgentStatus{}, fmt.Errorf("swarmremote: get %s: %w", sessionID, err)
	}
	var st CloudAgentStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return CloudAgentStatus{}, err
	}
	return st, nil
}

func (c *GrokCloudCLIClient) Transcript(ctx context.Context, sessionID string) ([]string, error) {
	out, err := c.run(ctx, c.binary, []string{"cloud", "transcript", sessionID}, "", nil)
	if err != nil {
		return nil, fmt.Errorf("swarmremote: transcript %s: %w", sessionID, err)
	}
	rawLines := strings.Split(strings.TrimSpace(string(out)), "\n")
	lines := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		if t := strings.TrimSpace(l); t != "" {
			lines = append(lines, t)
		}
	}
	return lines, nil
}

func (c *GrokCloudCLIClient) Abort(_ context.Context, _ string) error {
	// Grok Cloud CLI stops remote runs via scoped token revocation on the UKAR gateway.
	return nil
}

func (c *GrokCloudCLIClient) List(ctx context.Context) ([]CloudAgentStatus, error) {
	out, err := c.run(ctx, c.binary, []string{"cloud", "list", "--format", "json"}, "", nil)
	if err != nil {
		return nil, fmt.Errorf("swarmremote: list: %w", err)
	}
	var list []CloudAgentStatus
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func defaultCommandRunner(ctx context.Context, binary string, args []string, dir string, env map[string]string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if len(env) > 0 {
		for k, v := range env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	return cmd.Output()
}

func isLostCloudTransport(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "eof") ||
		strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "connection reset")
}
