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

// OpenAICompatEmbedder implements domaininference.Embedder against POST {base_url}/embeddings.
type OpenAICompatEmbedder struct {
	providerName string
	baseURL      string
	apiKeyEnv    string
	model        string
	httpClient   *http.Client
}

var _ domaininference.Embedder = (*OpenAICompatEmbedder)(nil)

// NewOpenAICompatEmbedder creates a generic OpenAI-compatible embedder.
func NewOpenAICompatEmbedder(providerName string, prov domaininference.ProviderConfig, model string) *OpenAICompatEmbedder {
	timeout := 120 * time.Second
	if prov.TimeoutSec > 0 {
		timeout = time.Duration(prov.TimeoutSec) * time.Second
	}
	return &OpenAICompatEmbedder{
		providerName: providerName,
		baseURL:      strings.TrimRight(strings.TrimSpace(prov.BaseURL), "/"),
		apiKeyEnv:    strings.TrimSpace(prov.APIKeyEnv),
		model:        strings.TrimSpace(model),
		httpClient:   &http.Client{Timeout: timeout},
	}
}

func (e *OpenAICompatEmbedder) Dimensions() int { return 768 }

func (e *OpenAICompatEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	if text == "" {
		return nil, domaininference.ErrEmptyInput
	}
	vecs, err := e.EmbedBatch(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	if len(vecs) == 0 {
		return nil, fmt.Errorf("provider %q returned empty embeddings", e.providerName)
	}
	return vecs[0], nil
}

func (e *OpenAICompatEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	for _, t := range texts {
		if t == "" {
			return nil, domaininference.ErrEmptyInput
		}
	}
	if e.baseURL == "" {
		return nil, fmt.Errorf("%w: provider %q missing base_url", domaininference.ErrNotConfigured, e.providerName)
	}
	if e.model == "" {
		return nil, fmt.Errorf("%w: provider %q has no embed model", domaininference.ErrNotConfigured, e.providerName)
	}
	var apiKey string
	if e.apiKeyEnv != "" {
		apiKey = strings.TrimSpace(os.Getenv(e.apiKeyEnv))
		if apiKey == "" {
			return nil, fmt.Errorf("%w: provider %q requires env %s", domaininference.ErrNotConfigured, e.providerName, e.apiKeyEnv)
		}
	}
	payload := map[string]any{
		"model": e.model,
		"input": texts,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, e.baseURL+"/embeddings", bytes.NewReader(raw))
	if err != nil {
		return nil, maskSecretErr(err, apiKey)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := e.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("provider %q embed failed: %s", e.providerName, maskSecret(err.Error(), apiKey))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("provider %q embed HTTP %d: %s", e.providerName, resp.StatusCode, maskSecret(strings.TrimSpace(string(body)), apiKey))
	}
	var out struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("provider %q decode embeddings: %w", e.providerName, err)
	}
	if len(out.Data) != len(texts) {
		return nil, fmt.Errorf("provider %q embeddings count %d != inputs %d", e.providerName, len(out.Data), len(texts))
	}
	vecs := make([][]float32, len(texts))
	for i, d := range out.Data {
		idx := d.Index
		if idx < 0 || idx >= len(vecs) {
			idx = i
		}
		vecs[idx] = d.Embedding
	}
	return vecs, nil
}

