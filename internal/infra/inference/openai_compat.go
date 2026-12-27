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

// OpenAICompatInference is a generic adapter for any OpenAI-compatible
// /chat/completions endpoint (Magnitude, OpenRouter, vLLM, LiteLLM, etc.).
type OpenAICompatInference struct {
	providerName    string
	baseURL         string
	apiKeyEnv       string
	model           string
	reasoningEffort string
	httpClient      *http.Client
}

var _ domaininference.LocalInference = (*OpenAICompatInference)(nil)

// NewOpenAICompatInference creates a generic OpenAI-compatible inference adapter.
func NewOpenAICompatInference(providerName string, prov domaininference.ProviderConfig, model string) *OpenAICompatInference {
	timeout := 120 * time.Second
	if prov.TimeoutSec > 0 {
		timeout = time.Duration(prov.TimeoutSec) * time.Second
	}
	return &OpenAICompatInference{
		providerName:    providerName,
		baseURL:         strings.TrimRight(strings.TrimSpace(prov.BaseURL), "/"),
		apiKeyEnv:       strings.TrimSpace(prov.APIKeyEnv),
		model:           strings.TrimSpace(model),
		reasoningEffort: strings.TrimSpace(prov.ReasoningEffort),
		httpClient:      &http.Client{Timeout: timeout},
	}
}

func (c *OpenAICompatInference) Complete(ctx context.Context, req domaininference.CompletionRequest) (string, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return "", domaininference.ErrEmptyInput
	}
	if c.baseURL == "" {
		return "", fmt.Errorf("%w: provider %q missing base_url", domaininference.ErrNotConfigured, c.providerName)
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = c.model
	}
	if model == "" {
		return "", fmt.Errorf("%w: provider %q has no model", domaininference.ErrNotConfigured, c.providerName)
	}
	var apiKey string
	if c.apiKeyEnv != "" {
		apiKey = strings.TrimSpace(os.Getenv(c.apiKeyEnv))
		if apiKey == "" {
			return "", fmt.Errorf("%w: provider %q requires env %s", domaininference.ErrNotConfigured, c.providerName, c.apiKeyEnv)
		}
	}

	msgs := make([]map[string]string, 0, 2)
	if sys := strings.TrimSpace(req.System); sys != "" {
		msgs = append(msgs, map[string]string{"role": "system", "content": sys})
	}
	msgs = append(msgs, map[string]string{"role": "user", "content": req.Prompt})

	payload := map[string]any{
		"model":    model,
		"messages": msgs,
	}
	if req.MaxTokens > 0 {
		payload["max_tokens"] = req.MaxTokens
	}
	if req.Temperature != nil {
		payload["temperature"] = *req.Temperature
	}
	if req.TopP != nil {
		payload["top_p"] = *req.TopP
	}
	if req.Seed != nil {
		payload["seed"] = *req.Seed
	}
	if c.reasoningEffort != "" {
		payload["reasoning_effort"] = c.reasoningEffort
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(rawBody))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("provider %q request failed: %w", c.providerName, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("provider %q returned HTTP %d: %s", c.providerName, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("provider %q decode response: %w", c.providerName, err)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("provider %q returned empty choices for model %q", c.providerName, model)
	}
	msg := out.Choices[0].Message
	if strings.TrimSpace(msg.Content) != "" {
		return msg.Content, nil
	}
	if strings.TrimSpace(msg.ReasoningContent) != "" {
		return msg.ReasoningContent, nil
	}
	return "", fmt.Errorf("provider %q returned empty completion for model %q", c.providerName, model)
}
