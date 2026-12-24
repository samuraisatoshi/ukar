package opencodeserve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"time"
)

const (
	basicAuthUser = "opencode"
	maxBodyBytes  = 4 << 20
)

// Client talks to one `opencode serve` instance over the HTTP API measured on
// opencode v2.3.x. The contract record is
// obsidian-vault/14-Domain-Design/opencode-v2-http-contract.md.
type Client struct {
	baseURL    string
	password   string
	version    string
	httpClient *http.Client
}

// NewClient builds a Client for 127.0.0.1:port with Basic Auth (user
// "opencode"). serverVersion is the text of `opencode --version`; every error
// names it. An empty value is reported as "version unknown".
func NewClient(port int, password, serverVersion string) *Client {
	return &Client{
		baseURL:    fmt.Sprintf("http://127.0.0.1:%d", port),
		password:   password,
		version:    serverVersion,
		httpClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// ErrUnauthorized means the server rejected the Basic Auth password (HTTP 401).
var ErrUnauthorized = errors.New("opencodeserve: server rejected the password (HTTP 401)")

// ContractError means the server answered outside the measured contract: a page
// instead of JSON, or JSON without the expected field. The message names the
// method, the path and the server version.
type ContractError struct {
	Method, Path, Version, Detail string
}

func (e *ContractError) Error() string {
	return fmt.Sprintf("opencodeserve: %s %s: %s (server %s; contract measured on opencode v2.3.x)",
		e.Method, e.Path, e.Detail, versionLabel(e.Version))
}

func versionLabel(v string) string {
	if v == "" {
		return "version unknown"
	}
	return v
}

// APIError is an error answer in the server's own shape: {"_tag", "message"}.
type APIError struct {
	Method, Path, Version string
	Status                int
	Tag, Message          string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("opencodeserve: %s %s: HTTP %d %s: %s (server %s)",
		e.Method, e.Path, e.Status, e.Tag, e.Message, versionLabel(e.Version))
}

func (c *Client) contractErr(method, path, detail string) error {
	return &ContractError{Method: method, Path: path, Version: c.version, Detail: detail}
}

// send performs one request and returns status, headers and the raw body.
func (c *Client) send(ctx context.Context, method, path string, body any) (int, http.Header, []byte, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, nil, fmt.Errorf("opencodeserve: marshal request for %s %s: %w", method, path, err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("opencodeserve: build request %s %s: %w", method, path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.SetBasicAuth(basicAuthUser, c.password)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("opencodeserve: %s %s (server %s): %w", method, path, versionLabel(c.version), err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return 0, nil, nil, fmt.Errorf("opencodeserve: read answer of %s %s (server %s): %w", method, path, versionLabel(c.version), err)
	}
	return resp.StatusCode, resp.Header, raw, nil
}

func isJSON(h http.Header) bool {
	mediaType, _, err := mime.ParseMediaType(h.Get("Content-Type"))
	return err == nil && mediaType == "application/json"
}

// call sends one request, requires HTTP status want, and decodes the JSON body
// into out (nil out: no body is read, as for 204). A non-JSON answer on a path
// that must return JSON is a ContractError. A JSON error answer is an APIError.
func (c *Client) call(ctx context.Context, method, path string, body any, want int, out any) error {
	status, hdr, raw, err := c.send(ctx, method, path, body)
	if err != nil {
		return err
	}
	if status == http.StatusUnauthorized {
		return fmt.Errorf("%w: %s %s (server %s)", ErrUnauthorized, method, path, versionLabel(c.version))
	}
	if status != want {
		if !isJSON(hdr) {
			return c.contractErr(method, path, fmt.Sprintf("HTTP %d with content type %q, expected application/json", status, hdr.Get("Content-Type")))
		}
		var wire struct {
			Tag     string `json:"_tag"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			return c.contractErr(method, path, fmt.Sprintf("HTTP %d with a JSON body that does not decode: %v", status, err))
		}
		return &APIError{Method: method, Path: path, Version: c.version, Status: status, Tag: wire.Tag, Message: wire.Message}
	}
	if out == nil {
		return nil
	}
	if !isJSON(hdr) {
		return c.contractErr(method, path, fmt.Sprintf("answered content type %q, expected application/json", hdr.Get("Content-Type")))
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return c.contractErr(method, path, fmt.Sprintf("JSON body does not decode: %v", err))
	}
	return nil
}

// Ping is the readiness check: GET /api/session must answer 200 with a JSON
// object that has a data field. v2.3.0 answers the old path GET /session/status
// with a web page, so only the /api paths prove the API is up.
func (c *Client) Ping(ctx context.Context) error {
	const path = "/api/session"
	var out struct {
		Data json.RawMessage `json:"data"`
	}
	if err := c.call(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return err
	}
	if len(out.Data) == 0 {
		return c.contractErr(http.MethodGet, path, "JSON answer has no data field")
	}
	return nil
}
