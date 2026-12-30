package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
)

const (
	defaultGeminiBaseURL = "https://generativelanguage.googleapis.com"
	geminiMaxBatchEmbed  = 100
	geminiMaxRetries     = 4
	geminiBaseRetryDelay = 2 * time.Second
	geminiMaxRetryDelay  = 90 * time.Second
)

var (
	geminiSleepFn  = sleepWithContext
	geminiJitterFn = defaultRetryJitter
)

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func defaultRetryJitter(base time.Duration) time.Duration {
	if base <= 0 {
		return 0
	}
	maxExtra := base / 4
	if maxExtra <= 0 {
		return 0
	}
	return time.Duration(rand.Int64N(int64(maxExtra) + 1))
}

func parseGeminiRetryDelay(body []byte) (time.Duration, bool) {
	var env struct {
		Error struct {
			Details []struct {
				Type       string `json:"@type"`
				RetryDelay string `json:"retryDelay"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return 0, false
	}
	for _, d := range env.Error.Details {
		if strings.HasSuffix(d.Type, "RetryInfo") && strings.TrimSpace(d.RetryDelay) != "" {
			if dur, err := time.ParseDuration(strings.TrimSpace(d.RetryDelay)); err == nil && dur > 0 {
				return dur, true
			}
		}
	}
	return 0, false
}

func parseRetryAfterHeader(val string) (time.Duration, bool) {
	v := strings.TrimSpace(val)
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.ParseFloat(v, 64); err == nil && secs > 0 {
		return time.Duration(secs * float64(time.Second)), true
	}
	if ts, err := http.ParseTime(v); err == nil {
		if d := time.Until(ts); d > 0 {
			return d, true
		}
	}
	return 0, false
}

func computeGeminiRetryDelay(attempt int, body []byte, retryAfter string) time.Duration {
	base := geminiBaseRetryDelay << attempt
	if d, ok := parseGeminiRetryDelay(body); ok {
		base = d
	} else if d, ok := parseRetryAfterHeader(retryAfter); ok {
		base = d
	}
	delay := base + geminiJitterFn(base)
	if delay > geminiMaxRetryDelay {
		delay = geminiMaxRetryDelay
	}
	return delay
}

func doGeminiEmbedHTTP(
	ctx context.Context,
	hc *http.Client,
	providerName, opName, endpoint, apiKey string,
	payload []byte,
	maxReadBytes int64,
) ([]byte, error) {
	for attempt := 0; attempt <= geminiMaxRetries; attempt++ {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return nil, maskSecretErr(err, apiKey)
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("x-goog-api-key", apiKey)

		resp, err := hc.Do(httpReq)
		if err != nil {
			return nil, fmt.Errorf("provider %q %s failed: %s", providerName, opName, maskSecret(err.Error(), apiKey))
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxReadBytes))
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return body, nil
		}
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable
		if retryable && attempt < geminiMaxRetries {
			delay := computeGeminiRetryDelay(attempt, body, resp.Header.Get("Retry-After"))
			if serr := geminiSleepFn(ctx, delay); serr != nil {
				return nil, fmt.Errorf("provider %q %s cancelled during retry backoff: %w", providerName, opName, serr)
			}
			continue
		}
		return nil, fmt.Errorf("provider %q %s HTTP %d: %s", providerName, opName, resp.StatusCode, maskSecret(strings.TrimSpace(string(body)), apiKey))
	}
	return nil, fmt.Errorf("provider %q %s failed after retries", providerName, opName)
}

// GeminiAPIInference calls Google Gemini's native generateContent endpoint with x-goog-api-key.
type GeminiAPIInference struct {
	providerName string
	baseURL      string
	apiKeyEnv    string
	model        string
	httpClient   *http.Client
}

var _ domaininference.LocalInference = (*GeminiAPIInference)(nil)

// NewGeminiAPIInference creates a native Gemini API adapter.
func NewGeminiAPIInference(providerName string, prov domaininference.ProviderConfig, model string) *GeminiAPIInference {
	base := strings.TrimRight(strings.TrimSpace(prov.BaseURL), "/")
	if base == "" {
		base = defaultGeminiBaseURL
	}
	keyEnv := strings.TrimSpace(prov.APIKeyEnv)
	if keyEnv == "" {
		keyEnv = "GEMINI_API_KEY"
	}
	timeout := 120 * time.Second
	if prov.TimeoutSec > 0 {
		timeout = time.Duration(prov.TimeoutSec) * time.Second
	}
	return &GeminiAPIInference{
		providerName: providerName,
		baseURL:      base,
		apiKeyEnv:    keyEnv,
		model:        strings.TrimSpace(model),
		httpClient:   &http.Client{Timeout: timeout},
	}
}

func (c *GeminiAPIInference) Complete(ctx context.Context, req domaininference.CompletionRequest) (string, error) {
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
	endpoint := geminiEndpoint(c.baseURL, model, "generateContent")
	return doGeminiGenerate(ctx, c.httpClient, c.providerName, endpoint, apiKey, req)
}

func geminiModelName(model string) string {
	return strings.TrimPrefix(strings.TrimSpace(model), "models/")
}

func geminiModelResource(model string) string {
	return "models/" + geminiModelName(model)
}

func geminiEndpoint(base, model, action string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	m := url.PathEscape(geminiModelName(model))
	if strings.HasSuffix(b, "/v1") || strings.HasSuffix(b, "/v1beta") {
		return fmt.Sprintf("%s/models/%s:%s", b, m, action)
	}
	return fmt.Sprintf("%s/v1beta/models/%s:%s", b, m, action)
}

// l2Normalize returns a unit-length copy of v for accurate cosine similarity on
// Matryoshka-truncated vectors (for example gemini-embedding-001 at 768 dims).
func l2Normalize(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		f := float64(x)
		sum += f * f
	}
	if sum == 0 {
		return v
	}
	inv := float32(1.0 / math.Sqrt(sum))
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x * inv
	}
	return out
}

func doGeminiGenerate(ctx context.Context, hc *http.Client, providerName, endpoint, apiKey string, req domaininference.CompletionRequest) (string, error) {
	payload := map[string]any{
		"contents": []map[string]any{
			{"role": "user", "parts": []map[string]string{{"text": req.Prompt}}},
		},
	}
	if sys := strings.TrimSpace(req.System); sys != "" {
		payload["systemInstruction"] = map[string]any{
			"parts": []map[string]string{{"text": sys}},
		}
	}
	genCfg := map[string]any{}
	if req.MaxTokens > 0 {
		genCfg["maxOutputTokens"] = req.MaxTokens
	}
	if req.Temperature != nil {
		genCfg["temperature"] = *req.Temperature
	}
	if req.TopP != nil {
		genCfg["topP"] = *req.TopP
	}
	if req.TopK != nil {
		genCfg["topK"] = *req.TopK
	}
	if len(genCfg) > 0 {
		payload["generationConfig"] = genCfg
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
	if apiKey != "" {
		httpReq.Header.Set("x-goog-api-key", apiKey)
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
	var out struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("provider %q decode gemini response: %w", providerName, err)
	}
	if len(out.Candidates) == 0 {
		return "", fmt.Errorf("provider %q returned empty candidates", providerName)
	}
	var parts []string
	for _, p := range out.Candidates[0].Content.Parts {
		if p.Text != "" {
			parts = append(parts, p.Text)
		}
	}
	if len(parts) == 0 {
		return "", fmt.Errorf("provider %q returned empty candidate text", providerName)
	}
	return strings.Join(parts, ""), nil
}

// GeminiAPIEmbedder implements domaininference.Embedder via Gemini's embedContent API.
type GeminiAPIEmbedder struct {
	providerName string
	baseURL      string
	apiKeyEnv    string
	model        string
	httpClient   *http.Client
}

var _ domaininference.Embedder = (*GeminiAPIEmbedder)(nil)

// NewGeminiAPIEmbedder creates a native Gemini API embedder.
func NewGeminiAPIEmbedder(providerName string, prov domaininference.ProviderConfig, model string) *GeminiAPIEmbedder {
	base := strings.TrimRight(strings.TrimSpace(prov.BaseURL), "/")
	if base == "" {
		base = defaultGeminiBaseURL
	}
	keyEnv := strings.TrimSpace(prov.APIKeyEnv)
	if keyEnv == "" {
		keyEnv = "GEMINI_API_KEY"
	}
	timeout := 120 * time.Second
	if prov.TimeoutSec > 0 {
		timeout = time.Duration(prov.TimeoutSec) * time.Second
	}
	return &GeminiAPIEmbedder{
		providerName: providerName,
		baseURL:      base,
		apiKeyEnv:    keyEnv,
		model:        strings.TrimSpace(model),
		httpClient:   &http.Client{Timeout: timeout},
	}
}

func (e *GeminiAPIEmbedder) Dimensions() int { return 768 }

func (e *GeminiAPIEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	if text == "" {
		return nil, domaininference.ErrEmptyInput
	}
	if e.model == "" {
		return nil, fmt.Errorf("%w: provider %q has no embed model", domaininference.ErrNotConfigured, e.providerName)
	}
	apiKey := strings.TrimSpace(os.Getenv(e.apiKeyEnv))
	if apiKey == "" {
		return nil, fmt.Errorf("%w: provider %q requires env %s", domaininference.ErrNotConfigured, e.providerName, e.apiKeyEnv)
	}
	endpoint := geminiEndpoint(e.baseURL, e.model, "embedContent")
	payload := map[string]any{
		"content": map[string]any{
			"parts": []map[string]string{{"text": text}},
		},
		"outputDimensionality": e.Dimensions(),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	body, err := doGeminiEmbedHTTP(ctx, e.httpClient, e.providerName, "embed", endpoint, apiKey, raw, 4*1024*1024)
	if err != nil {
		return nil, err
	}
	var out struct {
		Embedding struct {
			Values []float32 `json:"values"`
		} `json:"embedding"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("provider %q decode embed response: %w", e.providerName, err)
	}
	if len(out.Embedding.Values) == 0 {
		return nil, fmt.Errorf("provider %q returned empty embedding values", e.providerName)
	}
	return l2Normalize(out.Embedding.Values), nil
}

func (e *GeminiAPIEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	for _, t := range texts {
		if t == "" {
			return nil, domaininference.ErrEmptyInput
		}
	}
	if e.model == "" {
		return nil, fmt.Errorf("%w: provider %q has no embed model", domaininference.ErrNotConfigured, e.providerName)
	}
	apiKey := strings.TrimSpace(os.Getenv(e.apiKeyEnv))
	if apiKey == "" {
		return nil, fmt.Errorf("%w: provider %q requires env %s", domaininference.ErrNotConfigured, e.providerName, e.apiKeyEnv)
	}

	endpoint := geminiEndpoint(e.baseURL, e.model, "batchEmbedContents")
	modelRes := geminiModelResource(e.model)
	dims := e.Dimensions()
	vecs := make([][]float32, 0, len(texts))

	for start := 0; start < len(texts); start += geminiMaxBatchEmbed {
		end := start + geminiMaxBatchEmbed
		if end > len(texts) {
			end = len(texts)
		}
		chunk := texts[start:end]
		reqs := make([]map[string]any, len(chunk))
		for i, t := range chunk {
			reqs[i] = map[string]any{
				"model": modelRes,
				"content": map[string]any{
					"parts": []map[string]string{{"text": t}},
				},
				"outputDimensionality": dims,
			}
		}
		raw, err := json.Marshal(map[string]any{"requests": reqs})
		if err != nil {
			return nil, err
		}
		body, err := doGeminiEmbedHTTP(ctx, e.httpClient, e.providerName, "batch embed", endpoint, apiKey, raw, 16*1024*1024)
		if err != nil {
			return nil, err
		}
		var out struct {
			Embeddings []struct {
				Values []float32 `json:"values"`
			} `json:"embeddings"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			return nil, fmt.Errorf("provider %q decode batch embed response: %w", e.providerName, err)
		}
		if len(out.Embeddings) != len(chunk) {
			return nil, fmt.Errorf("provider %q batch embeddings count %d != inputs %d", e.providerName, len(out.Embeddings), len(chunk))
		}
		for _, emb := range out.Embeddings {
			if len(emb.Values) == 0 {
				return nil, fmt.Errorf("provider %q returned empty embedding values", e.providerName)
			}
			vecs = append(vecs, l2Normalize(emb.Values))
		}
	}
	return vecs, nil
}
