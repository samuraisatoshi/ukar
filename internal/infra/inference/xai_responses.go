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

const defaultXAIBaseURL = "https://api.x.ai"

// XAIResponsesInference calls xAI's native Responses API (POST /v1/responses).
// Used by Grok Bot and other xAI API-key deployments.
type XAIResponsesInference struct {
	providerName string
	baseURL      string
	apiKeyEnv    string
	model        string
	httpClient   *http.Client
}

var _ domaininference.LocalInference = (*XAIResponsesInference)(nil)

// NewXAIResponsesInference creates a native xAI Responses API adapter.
func NewXAIResponsesInference(providerName string, prov domaininference.ProviderConfig, model string) *XAIResponsesInference {
	base := strings.TrimRight(strings.TrimSpace(prov.BaseURL), "/")
	if base == "" {
		base = defaultXAIBaseURL
	}
	keyEnv := strings.TrimSpace(prov.APIKeyEnv)
	if keyEnv == "" {
		keyEnv = "XAI_API_KEY"
	}
	timeout := 120 * time.Second
	if prov.TimeoutSec > 0 {
		timeout = time.Duration(prov.TimeoutSec) * time.Second
	}
	return &XAIResponsesInference{
		providerName: providerName,
		baseURL:      base,
		apiKeyEnv:    keyEnv,
		model:        strings.TrimSpace(model),
		httpClient:   &http.Client{Timeout: timeout},
	}
}

func (c *XAIResponsesInference) endpointURL() string {
	if strings.HasSuffix(c.baseURL, "/v1") {
		return c.baseURL + "/responses"
	}
	return c.baseURL + "/v1/responses"
}

func (c *XAIResponsesInference) Complete(ctx context.Context, req domaininference.CompletionRequest) (string, error) {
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
	return doResponsesRequest(ctx, c.httpClient, c.providerName, c.endpointURL(), apiKey, model, req)
}

func doResponsesRequest(ctx context.Context, hc *http.Client, providerName, url, apiKey, model string, req domaininference.CompletionRequest) (string, error) {
	payload := map[string]any{
		"model": model,
		"input": req.Prompt,
	}
	if sys := strings.TrimSpace(req.System); sys != "" {
		payload["instructions"] = sys
	}
	if req.MaxTokens > 0 {
		payload["max_output_tokens"] = req.MaxTokens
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
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return "", maskSecretErr(err, apiKey)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	}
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
	text, err := parseResponsesText(body)
	if err != nil {
		return "", fmt.Errorf("provider %q: %w", providerName, err)
	}
	return text, nil
}

func parseResponsesText(body []byte) (string, error) {
	var out struct {
		OutputText string `json:"output_text"`
		Output     []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("decode responses payload: %w", err)
	}
	if strings.TrimSpace(out.OutputText) != "" {
		return out.OutputText, nil
	}
	var parts []string
	for _, item := range out.Output {
		for _, c := range item.Content {
			if (c.Type == "output_text" || c.Type == "text" || c.Type == "") && strings.TrimSpace(c.Text) != "" {
				parts = append(parts, c.Text)
			}
		}
	}
	if len(parts) == 0 {
		return "", fmt.Errorf("empty output_text in responses payload")
	}
	return strings.Join(parts, ""), nil
}

func maskSecret(msg, secret string) string {
	if secret == "" {
		return msg
	}
	return strings.ReplaceAll(msg, secret, "[MASKED]")
}

func maskSecretErr(err error, secret string) error {
	if err == nil || secret == "" || !strings.Contains(err.Error(), secret) {
		return err
	}
	return fmt.Errorf("%s", maskSecret(err.Error(), secret))
}

