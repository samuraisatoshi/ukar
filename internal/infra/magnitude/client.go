// Package magnitude implements an OpenAI-compatible local inference client
// targeting Magnitude (default http://127.0.0.1:10100/inference/v1).
package magnitude

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// DefaultBaseURL is Magnitude's default OpenAI-compatible local endpoint.
const DefaultBaseURL = "http://127.0.0.1:10100/inference/v1"

const (
	defaultInferenceTimeout = 180 * time.Second
	defaultProbeTimeout     = 5 * time.Second
	maxResponseBytes        = 16 << 20 // 16 MiB safety cap
)

// Client calls Magnitude's OpenAI-compatible HTTP endpoints.
type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
	probeHTTP  *http.Client
}

// NewClient constructs a Client from $MAGNITUDE_URL (falling back to
// DefaultBaseURL) and optional $MAGNITUDE_API_KEY.
func NewClient() *Client {
	return NewClientWithURL(os.Getenv("MAGNITUDE_URL"), os.Getenv("MAGNITUDE_API_KEY"))
}

// NewClientWithURL constructs a Client pointing at baseURL with optional apiKey.
func NewClientWithURL(baseURL, apiKey string) *Client {
	u := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if u == "" {
		u = DefaultBaseURL
	}
	return &Client{
		baseURL:    u,
		apiKey:     strings.TrimSpace(apiKey),
		httpClient: &http.Client{Timeout: defaultInferenceTimeout},
		probeHTTP:  &http.Client{Timeout: defaultProbeTimeout},
	}
}

// BaseURL returns the normalized base URL without a trailing slash.
func (c *Client) BaseURL() string {
	return c.baseURL
}

// Available reports whether Magnitude answers HTTP 200 on GET /models.
func (c *Client) Available(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/models", nil)
	if err != nil {
		return false
	}
	c.applyAuth(req)
	resp, err := c.probeHTTP.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

type modelsResponse struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

// ListModels queries GET /models and returns the loaded model IDs.
func (c *Client) ListModels(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/models", nil)
	if err != nil {
		return nil, fmt.Errorf("magnitude: build /models request: %w", err)
	}
	c.applyAuth(req)
	resp, err := c.probeHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("magnitude: GET /models: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("magnitude: read /models response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("magnitude: GET /models status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out modelsResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("magnitude: decode /models response: %w", err)
	}
	ids := make([]string, 0, len(out.Data))
	for _, m := range out.Data {
		if id := strings.TrimSpace(m.ID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (c *Client) postJSON(ctx context.Context, path string, reqBody any, out any) error {
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return fmt.Errorf("magnitude: marshal %s request: %w", path, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("magnitude: build %s request: %w", path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	c.applyAuth(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("magnitude: POST %s: %w", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("magnitude: read %s response: %w", path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("magnitude: POST %s status %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("magnitude: decode %s response: %w", path, err)
		}
	}
	return nil
}

func (c *Client) applyAuth(req *http.Request) {
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
}
