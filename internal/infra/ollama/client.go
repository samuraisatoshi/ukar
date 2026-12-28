// Package ollama implements the domain inference ports (inference.Embedder,
// inference.LocalInference) against a local Ollama server. HTTP only — no SDK,
// no cgo. GPU/CPU execution is Ollama's responsibility, keeping ukar-core a
// pure-Go single binary.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultBaseURL = "http://localhost:11434"
	// defaultCloudBaseURL is the Ollama Cloud API endpoint, enabled only when
	// an ollama.cloud credential file is present (CD-OLLAMA-CLOUD-GATEWAY).
	defaultCloudBaseURL = "https://ollama.com"
	// cloudModelSuffix routes a model explicitly to Ollama Cloud. The suffix is
	// stripped before the request; routing never changes silently.
	cloudModelSuffix = "-cloud"
	// cloudCredFile is the dotenv credential file looked up in the process
	// working directory (ukar root when launched via dev/run.sh).
	cloudCredFile = "ollama.cloud"
	// envCloudVia chooses how "-cloud" models are served: "daemon" or "direct" (default).
	envCloudVia = "UKAR_OLLAMA_CLOUD_VIA"
)

// defaultCloudCooldown is how long the cloud sibling stays parked after a
// usage-limit response without a Retry-After hint. Ollama Cloud cooldowns are
// 4h/1w; 1h means we re-probe cheaply instead of guessing which one applied.
const defaultCloudCooldown = time.Hour

// Client is a minimal HTTP client for the Ollama REST API. When authKey is
// set (cloud client) every request carries an Authorization Bearer header and
// calls are serialized via mu — the free tier allows one model per process.
type Client struct {
	baseURL string
	http    *http.Client
	authKey string
	mu      *sync.Mutex
	// cloudViaDaemon (root client): "-cloud" names are served by the local daemon, name unchanged.
	cloudViaDaemon bool
	// cloud is the optional Ollama Cloud sibling, non-nil only when the
	// ollama.cloud credential file was found at boot.
	cloud *Client
	// fallbackModel (cloud sibling only) serves "-cloud" requests locally
	// while the cloud is in usage-limit cooldown (CD-OLLAMA-CLOUD-FALLBACK).
	fallbackModel string
	// coolingUntil (cloud sibling only, guarded by mu) parks the cloud after
	// a usage-limit response so we don't hammer a known-limited endpoint.
	coolingUntil time.Time
}

// NewClientWithURL builds a Client bound to an explicit baseURL without mutating env.
func NewClientWithURL(baseURL string) *Client {
	return NewClientWithAuth(baseURL, "", 300*time.Second)
}

// NewClientWithAuth builds a Client bound to baseURL with an optional Bearer API key.
// When apiKey is set, requests include Authorization: Bearer and serialize via mu.
func NewClientWithAuth(baseURL, apiKey string, timeout time.Duration) *Client {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = defaultBaseURL
	}
	if timeout <= 0 {
		timeout = 300 * time.Second
	}
	c := &Client{
		baseURL: base,
		authKey: strings.TrimSpace(apiKey),
		http:    &http.Client{Timeout: timeout},
	}
	if c.authKey != "" {
		c.mu = &sync.Mutex{}
	}
	return c
}

// ChatMessage is a single message for Ollama's POST /api/chat endpoint.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model    string           `json:"model"`
	Messages []ChatMessage    `json:"messages"`
	Stream   bool             `json:"stream"`
	Options  *generateOptions `json:"options,omitempty"`
	Think    *bool            `json:"think,omitempty"`
}

type chatResponse struct {
	Message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"message"`
	Thinking   string `json:"thinking"`
	DoneReason string `json:"done_reason"`
}

// Chat calls POST /api/chat on the configured Ollama endpoint (local or cloud).
func (c *Client) Chat(ctx context.Context, model, system, prompt string, reqOpts *generateOptions, noThink bool) (string, error) {
	msgs := make([]ChatMessage, 0, 2)
	if sys := strings.TrimSpace(system); sys != "" {
		msgs = append(msgs, ChatMessage{Role: "system", Content: sys})
	}
	msgs = append(msgs, ChatMessage{Role: "user", Content: prompt})
	req := chatRequest{
		Model:    strings.TrimSpace(model),
		Messages: msgs,
		Stream:   false,
		Options:  reqOpts,
	}
	if noThink {
		off := false
		req.Think = &off
	}
	var out chatResponse
	if err := c.postJSON(ctx, "/api/chat", req, &out); err != nil {
		return "", err
	}
	if strings.TrimSpace(out.Message.Content) == "" {
		if out.DoneReason == "length" {
			return "", fmt.Errorf("ollama: model %s used the whole token budget before it wrote an answer (%d characters of reasoning)", model, len(out.Thinking))
		}
		return "", fmt.Errorf("ollama: model %s returned empty chat content", model)
	}
	return out.Message.Content, nil
}

// NewClient builds a Client. baseURL falls back to $OLLAMA_URL, then the
// default localhost endpoint. If an ollama.cloud credential file exists
// (path overridable via $UKAR_OLLAMA_CLOUD_FILE), a cloud sibling client is
// attached and models suffixed "-cloud" route to it via ForModel.
func NewClient() *Client {
	base := os.Getenv("OLLAMA_URL")
	if base == "" {
		base = defaultBaseURL
	}
	c := &Client{
		baseURL: base,
		// 300s (not 120s): batched indexing embeds up to 128 texts per call
		// (CD-RAG-INDEX-BATCH-TIMEOUT-FIX) and needs more headroom under load
		// than an interactive single-query embed would.
		http: &http.Client{Timeout: 300 * time.Second},
	}
	c.cloudViaDaemon = cloudViaDaemonFromEnv()
	if key, fallback := loadCloudConfig(); key != "" {
		cloudURL := os.Getenv("UKAR_OLLAMA_CLOUD_URL")
		if cloudURL == "" {
			cloudURL = defaultCloudBaseURL
		}
		c.cloud = &Client{
			baseURL:       cloudURL,
			http:          &http.Client{Timeout: 300 * time.Second},
			authKey:       key,
			mu:            &sync.Mutex{},
			fallbackModel: fallback,
		}
	}
	return c
}

// BaseURL is the address of the local Ollama server that this client calls ($OLLAMA_URL, or the localhost default).
// A caller that sends text elsewhere checks it first: this is the server of the core, whatever its address is.
func (c *Client) BaseURL() string { return c.baseURL }

// cloudViaDaemonFromEnv reads UKAR_OLLAMA_CLOUD_VIA: "daemon" serves "-cloud" names on the
// local daemon's own sign-in, "direct" or unset keeps the key route (CD-OLLAMA-CLOUD-VIA-DAEMON).
func cloudViaDaemonFromEnv() bool {
	switch v := strings.ToLower(strings.TrimSpace(os.Getenv(envCloudVia))); v {
	case "daemon":
		return true
	case "", "direct":
		return false
	default:
		slog.Warn("ollama: unknown "+envCloudVia+" value ignored, using the direct route", "value", v, "valid", "daemon|direct")
		return false
	}
}

// loadCloudConfig reads API_KEY and the optional FALLBACK_MODEL from the
// ollama.cloud dotenv file. Missing file or missing key returns "" (cloud
// disabled) — never an error, absence is the documented default. The key
// value is never logged.
func loadCloudConfig() (key, fallbackModel string) {
	path := os.Getenv("UKAR_OLLAMA_CLOUD_FILE")
	if path == "" {
		path = cloudCredFile
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "API_KEY="); ok {
			key = strings.Trim(strings.TrimSpace(v), `"'`)
		}
		if v, ok := strings.CutPrefix(line, "FALLBACK_MODEL="); ok {
			fallbackModel = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return key, fallbackModel
}

// ForModel resolves which client serves model. A "-cloud" suffix routes to the
// Ollama Cloud sibling with the suffix stripped; anything else stays local.
// A cloud sibling inside its usage-limit cooldown routes to the LOCAL client
// with the configured fallback model — loud (slog.Warn), never silent.
// Requesting a cloud model without a configured ollama.cloud file is an error
// with context.
func (c *Client) ForModel(model string) (*Client, string, error) {
	name, isCloud := strings.CutSuffix(model, cloudModelSuffix)
	if !isCloud {
		return c, model, nil
	}
	if c.cloudViaDaemon {
		return c, model, nil
	}
	if c.cloud == nil {
		return nil, "", fmt.Errorf("ollama: model %q requires Ollama Cloud but no %s credential file is configured", model, cloudCredFile)
	}
	if until, cooling := c.cloud.coolingState(); cooling {
		fb := c.cloud.localFallback(name)
		slog.Warn("ollama cloud em cooldown de limite — roteando para o local",
			"cloud_model", name, "fallback_model", fb, "cooling_until", until.Format(time.RFC3339))
		return c, fb, nil
	}
	return c.cloud, name, nil
}

// localFallback returns the model to run locally while the cloud is limited:
// the configured FALLBACK_MODEL or the stripped cloud model name.
func (c *Client) localFallback(stripped string) string {
	if c.fallbackModel != "" {
		return c.fallbackModel
	}
	return stripped
}

// coolingState reports whether the (cloud) client is inside a usage-limit
// cooldown window.
func (c *Client) coolingState() (time.Time, bool) {
	if c.mu == nil {
		return time.Time{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.coolingUntil, time.Now().Before(c.coolingUntil)
}

// StartCooldown parks the (cloud) client for d — called after a usage-limit
// response so subsequent "-cloud" requests fall back locally without another
// round-trip to a known-limited endpoint.
func (c *Client) StartCooldown(d time.Duration) {
	if c.mu == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.coolingUntil = time.Now().Add(d)
}

// statusError carries the HTTP status (and Retry-After when present) of a
// non-200 Ollama response so callers can classify usage-limit errors.
type statusError struct {
	status     int
	retryAfter time.Duration
	msg        string
}

func (e *statusError) Error() string { return e.msg }

// limitRE matches usage-limit wording in error bodies for non-429 statuses.
var limitRE = regexp.MustCompile(`(?i)usage limit|rate limit|quota`)

// AsLimitError classifies err as an Ollama Cloud usage-limit error and returns
// the cooldown to apply: Retry-After when the server sent one, else the
// defaultCloudCooldown re-probe window.
func AsLimitError(err error) (time.Duration, bool) {
	var se *statusError
	if !errors.As(err, &se) {
		return 0, false
	}
	if se.status != http.StatusTooManyRequests && !limitRE.MatchString(se.msg) {
		return 0, false
	}
	if se.retryAfter > 0 {
		return se.retryAfter, true
	}
	return defaultCloudCooldown, true
}

// IsCloud reports whether this client targets Ollama Cloud (Bearer configured).
func (c *Client) IsCloud() bool { return c.authKey != "" }

// Cloud returns the cloud sibling (nil when not configured).
func (c *Client) Cloud() *Client { return c.cloud }

// postJSON sends body as JSON to path and decodes the response into out.
// Cloud clients (authKey set) attach the Bearer header, serialize calls (free
// tier: one model per process) and mask the key out of any error text.
func (c *Client) postJSON(ctx context.Context, path string, body, out any) error {
	if c.mu != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(buf))
	if err != nil {
		return c.maskKey(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.authKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.authKey)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return c.maskKey(err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		// Read a bounded snippet of the body so actionable Ollama errors (e.g.
		// {"error":"model 'x' not found, try pulling it"}) reach the operator.
		// Typed as *statusError so callers can classify usage-limit responses.
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		var retryAfter time.Duration
		if ra := resp.Header.Get("Retry-After"); ra != "" {
			if secs, perr := strconv.Atoi(ra); perr == nil && secs > 0 {
				retryAfter = time.Duration(secs) * time.Second
			}
		}
		msg := fmt.Sprintf("ollama %s: status %d: %s", path, resp.StatusCode, bytes.TrimSpace(snippet))
		if c.authKey != "" {
			msg = strings.ReplaceAll(msg, c.authKey, "[MASKED]")
		}
		return &statusError{status: resp.StatusCode, retryAfter: retryAfter, msg: msg}
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// maskKey scrubs the cloud API key from err (org policy: credentials never
// surface in logs or error text). No-op for local clients.
func (c *Client) maskKey(err error) error {
	if err == nil || c.authKey == "" || !strings.Contains(err.Error(), c.authKey) {
		return err
	}
	return fmt.Errorf("%s", strings.ReplaceAll(err.Error(), c.authKey, "[MASKED]"))
}

// Available reports whether the Ollama server answers GET /api/tags. Used to
// skip integration tests cleanly when Ollama is absent.
func (c *Client) Available(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/tags", nil)
	if err != nil {
		return false
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode == http.StatusOK
}
