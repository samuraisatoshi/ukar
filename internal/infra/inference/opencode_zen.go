package inference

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

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
)

const (
	defaultOpenCodeZenBaseURL = "https://opencode.ai/zen/v1"
	anthropicAPIVersion       = "2023-06-01"
	defaultAnthropicMaxTokens = 4096
)

// OpenCodeZenInference calls OpenCode Zen using the native wire protocol required by each model family:
// anthropic_messages (/messages), openai_responses (/responses), gemini_api (/models/{m}:generateContent),
// or openai_compat (/chat/completions).
type OpenCodeZenInference struct {
	providerName string
	baseURL      string
	apiKeyEnv    string
	protocol     string
	model        string
	httpClient   *http.Client
	prov         domaininference.ProviderConfig
}

var _ domaininference.LocalInference = (*OpenCodeZenInference)(nil)

// NewOpenCodeZenInference creates a multi-protocol OpenCode Zen adapter.
func NewOpenCodeZenInference(providerName string, prov domaininference.ProviderConfig, model string) *OpenCodeZenInference {
	base := strings.TrimRight(strings.TrimSpace(prov.BaseURL), "/")
	if base == "" {
		base = defaultOpenCodeZenBaseURL
	}
	keyEnv := strings.TrimSpace(prov.APIKeyEnv)
	if keyEnv == "" {
		keyEnv = "OPENCODE_API_KEY"
	}
	proto := strings.ToLower(strings.TrimSpace(prov.Protocol))
	if proto == "" {
		proto = "auto"
	}
	timeout := 120 * time.Second
	if prov.TimeoutSec > 0 {
		timeout = time.Duration(prov.TimeoutSec) * time.Second
	}
	cp := prov
	cp.BaseURL = base
	cp.APIKeyEnv = keyEnv
	return &OpenCodeZenInference{
		providerName: providerName,
		baseURL:      base,
		apiKeyEnv:    keyEnv,
		protocol:     proto,
		model:        strings.TrimSpace(model),
		httpClient:   &http.Client{Timeout: timeout},
		prov:         cp,
	}
}

func resolveZenProtocol(configured, model string) string {
	switch strings.ToLower(strings.TrimSpace(configured)) {
	case "anthropic_messages", "openai_responses", "gemini_api", "openai_compat":
		return strings.ToLower(strings.TrimSpace(configured))
	}
	m := strings.ToLower(strings.TrimSpace(model))
	m = strings.TrimPrefix(m, "opencode/")
	switch {
	case strings.HasPrefix(m, "claude-"):
		return "anthropic_messages"
	case strings.HasPrefix(m, "gpt-5"), strings.HasPrefix(m, "o1"), strings.HasPrefix(m, "o3"),
		strings.HasPrefix(m, "o4"), strings.HasPrefix(m, "codex"):
		return "openai_responses"
	case strings.HasPrefix(m, "gemini-"):
		return "gemini_api"
	default:
		return "openai_compat"
	}
}

func (c *OpenCodeZenInference) Complete(ctx context.Context, req domaininference.CompletionRequest) (string, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return "", domaininference.ErrEmptyInput
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = c.model
	}
	if model == "" {
		return "", fmt.Errorf("%w: provider %q has no model", domaininference.ErrNotConfigured, c.providerName)
	}
	apiKey := strings.TrimSpace(os.Getenv(c.apiKeyEnv))
	if apiKey == "" {
		return "", fmt.Errorf("%w: provider %q requires env %s", domaininference.ErrNotConfigured, c.providerName, c.apiKeyEnv)
	}

	wireModel := strings.TrimPrefix(model, "opencode/")
	switch resolveZenProtocol(c.protocol, wireModel) {
	case "anthropic_messages":
		return doAnthropicMessages(ctx, c.httpClient, c.providerName, c.baseURL+"/messages", apiKey, wireModel, req)
	case "openai_responses":
		return doResponsesRequest(ctx, c.httpClient, c.providerName, c.baseURL+"/responses", apiKey, wireModel, req)
	case "gemini_api":
		endpoint := geminiEndpoint(c.baseURL, wireModel, "generateContent")
		return doGeminiGenerate(ctx, c.httpClient, c.providerName, endpoint, apiKey, req)
	default:
		compat := NewOpenAICompatInference(c.providerName, c.prov, wireModel)
		r := req
		r.Model = wireModel
		return compat.Complete(ctx, r)
	}
}

func doAnthropicMessages(ctx context.Context, hc *http.Client, providerName, endpoint, apiKey, model string, req domaininference.CompletionRequest) (string, error) {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = defaultAnthropicMaxTokens
	}
	payload := map[string]any{
		"model":      model,
		"max_tokens": maxTokens,
		"messages": []map[string]string{
			{"role": "user", "content": req.Prompt},
		},
	}
	if sys := strings.TrimSpace(req.System); sys != "" {
		payload["system"] = sys
	}
	if req.Temperature != nil {
		payload["temperature"] = *req.Temperature
	}
	if req.TopP != nil {
		payload["top_p"] = *req.TopP
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", maskSecretErr(err, apiKey)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", apiKey)
	httpReq.Header.Set("anthropic-version", anthropicAPIVersion)
	resp, err := hc.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("provider %q request failed: %s", providerName, maskSecret(err.Error(), apiKey))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("provider %q returned HTTP %d: %s", providerName, resp.StatusCode, maskSecret(strings.TrimSpace(string(body)), apiKey))
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("provider %q decode anthropic response: %w", providerName, err)
	}
	var parts []string
	for _, block := range out.Content {
		if (block.Type == "text" || block.Type == "") && block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	if len(parts) == 0 {
		return "", fmt.Errorf("provider %q returned empty anthropic content", providerName)
	}
	return strings.Join(parts, ""), nil
}

