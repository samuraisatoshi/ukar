package workerfactory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/workerfactory"
)

// MCPGatewayConfig binds an external API-key SDK turn to UKAR's /mcp/v1/stream gateway.
type MCPGatewayConfig struct {
	ServerURL string
	BotToken  string
	Label     string
}

// XAIResponsesClient calls xAI's Responses API (/v1/responses) in pure Go (CGO_ENABLED=0)
// with native remote MCP tool configuration pointing at UKAR /mcp/v1/stream.
type XAIResponsesClient struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
}

// RunTurn dispatches a single prompt with remote MCP tool authorization.
func (c *XAIResponsesClient) RunTurn(ctx context.Context, model, prompt string, gw MCPGatewayConfig) (string, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return "", fmt.Errorf("workerfactory: xai api key required")
	}
	if strings.TrimSpace(gw.ServerURL) != "" && strings.TrimSpace(gw.BotToken) == "" {
		return "", fmt.Errorf("workerfactory: mcp bot token required when gateway url is set")
	}
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if base == "" {
		base = "https://api.x.ai"
	}
	if model == "" {
		model = "grok-4"
	}
	label := gw.Label
	if label == "" {
		label = "ukar"
	}
	payload := map[string]any{
		"model": model,
		"input": prompt,
		"tools": []map[string]any{
			{
				"type":          "mcp",
				"server_label":  label,
				"server_url":    gw.ServerURL,
				"authorization": "Bearer " + gw.BotToken,
			},
		},
	}
	return postJSONWithHeader(ctx, c.HTTPClient, base+"/v1/responses", "Authorization", "Bearer "+c.APIKey, payload)
}

// GeminiAPIClient calls Gemini generateContent directly in pure Go (CGO_ENABLED=0).
type GeminiAPIClient struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
}

// RunTurn dispatches a single prompt with UKAR MCP gateway instructions.
func (c *GeminiAPIClient) RunTurn(ctx context.Context, model, prompt string, gw MCPGatewayConfig) (string, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return "", fmt.Errorf("workerfactory: gemini api key required")
	}
	if strings.TrimSpace(gw.ServerURL) != "" && strings.TrimSpace(gw.BotToken) == "" {
		return "", fmt.Errorf("workerfactory: mcp bot token required when gateway url is set")
	}
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if base == "" {
		base = "https://generativelanguage.googleapis.com"
	}
	if model == "" {
		model = "gemini-2.5-pro"
	}
	label := gw.Label
	if label == "" {
		label = "ukar"
	}
	endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent", base, url.PathEscape(model))
	// Gemini generateContent does not accept remote MCP bearer headers like xAI Responses.
	// Never embed gw.BotToken in systemInstruction prompt text to prevent token leakage.
	sysText := "Use UKAR MCP gateway " + label + " at " + gw.ServerURL
	payload := map[string]any{
		"contents": []map[string]any{
			{"role": "user", "parts": []map[string]string{{"text": prompt}}},
		},
		"systemInstruction": map[string]any{
			"parts": []map[string]string{{"text": sysText}},
		},
	}
	return postJSONWithHeader(ctx, c.HTTPClient, endpoint, "x-goog-api-key", c.APIKey, payload)
}

func postJSONWithHeader(ctx context.Context, hc *http.Client, url, authHeader, authValue string, payload any) (string, error) {
	if hc == nil {
		hc = http.DefaultClient
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(authHeader, authValue)
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 512 {
			msg = msg[:512] + "..."
		}
		return "", fmt.Errorf("workerfactory: provider HTTP %d: %s", resp.StatusCode, msg)
	}
	return string(body), nil
}

// Compile-time safety check that MaskFingerprint stays available.
var _ = domain.MaskFingerprint
