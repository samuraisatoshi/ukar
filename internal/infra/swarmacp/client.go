package swarmacp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
)

// MCPServerSpec describes one stdio or Streamable HTTP MCP server injected into an ACP worker session.
type MCPServerSpec struct {
	Name    string            `json:"name"`
	Type    string            `json:"type,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// NewSessionParams configures a new isolated ACP worker session.
type NewSessionParams struct {
	Cwd        string            `json:"cwd"`
	Title      string            `json:"title"`
	MCPServers []MCPServerSpec   `json:"mcpServers,omitempty"`
	Sandbox    string            `json:"sandbox,omitempty"`
	MaxTurns   int               `json:"maxTurns,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
}

// SessionInfo summarizes an existing ACP session returned by listSessions.
type SessionInfo struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// StatusResult reports live ACP session state and optional progress line.
type StatusResult struct {
	State    string `json:"state"`
	Progress string `json:"progress,omitempty"`
	ErrType  string `json:"errType,omitempty"`
	Message  string `json:"message,omitempty"`
}

type rpcRequest struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      int64       `json:"id"`
	Method  string      `json:"method"`
	Params  interface{} `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("acp rpc error %d: %s", e.Code, e.Message) }

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int64           `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Client speaks JSON-RPC 2.0 to an ACP endpoint over HTTP loopback or stdio.
type Client struct {
	baseURL string
	token   string
	httpCli *http.Client

	stdioMu sync.Mutex
	reader  *bufio.Reader
	writer  io.Writer

	seq atomic.Int64
}

// NewHTTPClient creates an ACP client for an authenticated loopback HTTP endpoint.
func NewHTTPClient(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		httpCli: &http.Client{Timeout: 30 * time.Second},
	}
}

// NewStdioClient creates an ACP client speaking newline-delimited JSON-RPC over r/w.
func NewStdioClient(r io.Reader, w io.Writer) *Client {
	return &Client{
		reader: bufio.NewReader(r),
		writer: w,
	}
}

func (c *Client) call(ctx context.Context, method string, params, out interface{}) error {
	reqBody := rpcRequest{JSONRPC: "2.0", ID: c.seq.Add(1), Method: method, Params: params}
	raw, err := json.Marshal(reqBody)
	if err != nil {
		return err
	}
	var resp rpcResponse
	if c.reader != nil && c.writer != nil {
		if err := c.callStdio(raw, &resp); err != nil {
			return err
		}
	} else {
		if err := c.callHTTP(ctx, raw, &resp); err != nil {
			return err
		}
	}
	if resp.Error != nil {
		return resp.Error
	}
	if out != nil && len(resp.Result) > 0 {
		return json.Unmarshal(resp.Result, out)
	}
	return nil
}

func (c *Client) callHTTP(ctx context.Context, raw []byte, out *rpcResponse) error {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/acp", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.token)
	}
	httpResp, err := c.httpCli.Do(httpReq)
	if err != nil {
		return err
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(httpResp.Body, 512))
		return fmt.Errorf("swarmacp: http %d: %s", httpResp.StatusCode, strings.TrimSpace(string(b)))
	}
	return json.NewDecoder(httpResp.Body).Decode(out)
}

func (c *Client) callStdio(raw []byte, out *rpcResponse) error {
	c.stdioMu.Lock()
	defer c.stdioMu.Unlock()
	if _, err := c.writer.Write(append(raw, '\n')); err != nil {
		return err
	}
	line, err := c.reader.ReadBytes('\n')
	if err != nil {
		return err
	}
	return json.Unmarshal(line, out)
}

// Initialize performs the ACP initialize handshake.
func (c *Client) Initialize(ctx context.Context, clientName string) error {
	return c.call(ctx, "initialize", map[string]string{"client": clientName, "protocolVersion": "1"}, nil)
}

// NewSession creates an isolated ACP session. Transport/EOF errors wrap as LostAnswerError.
func (c *Client) NewSession(ctx context.Context, params NewSessionParams) (string, error) {
	var res struct {
		SessionID string `json:"sessionId"`
	}
	if err := c.call(ctx, "session/new", params, &res); err != nil {
		if isLostTransport(err) {
			return "", &swarmapp.LostAnswerError{Op: "acp.session/new", Err: err}
		}
		return "", err
	}
	if strings.TrimSpace(res.SessionID) == "" {
		return "", &swarmapp.LostAnswerError{Op: "acp.session/new", Err: errors.New("empty sessionId")}
	}
	return res.SessionID, nil
}

// Prompt sends text to sessionID and returns the prompt timestamp in milliseconds.
func (c *Client) Prompt(ctx context.Context, sessionID, text string) (int64, error) {
	var res struct {
		PromptMs int64 `json:"promptMs"`
	}
	if err := c.call(ctx, "session/prompt", map[string]string{"sessionId": sessionID, "prompt": text}, &res); err != nil {
		return 0, err
	}
	if res.PromptMs == 0 {
		res.PromptMs = time.Now().UnixMilli()
	}
	return res.PromptMs, nil
}

// Status queries sessionID execution state and latest progress text.
func (c *Client) Status(ctx context.Context, sessionID string) (StatusResult, error) {
	var res StatusResult
	err := c.call(ctx, "session/status", map[string]string{"sessionId": sessionID}, &res)
	return res, err
}

// Cancel stops a running ACP session.
func (c *Client) Cancel(ctx context.Context, sessionID string) error {
	return c.call(ctx, "session/cancel", map[string]string{"sessionId": sessionID}, nil)
}

// Delete removes an ACP session.
func (c *Client) Delete(ctx context.Context, sessionID string) error {
	return c.call(ctx, "session/delete", map[string]string{"sessionId": sessionID}, nil)
}

// ListSessions lists active sessions for orphan reconciliation.
func (c *Client) ListSessions(ctx context.Context) ([]SessionInfo, error) {
	var res struct {
		Sessions []SessionInfo `json:"sessions"`
	}
	if err := c.call(ctx, "session/list", map[string]any{}, &res); err != nil {
		return nil, err
	}
	return res.Sessions, nil
}

func isLostTransport(err error) bool {
	var rpcErr *rpcError
	if errors.As(err, &rpcErr) {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "eof") ||
		strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "broken pipe")
}
