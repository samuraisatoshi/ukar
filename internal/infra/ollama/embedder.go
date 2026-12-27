package ollama

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

const (
	defaultEmbedDims = 768
)

// OllamaEmbedder implements inference.Embedder via Ollama's /api/embed.
type OllamaEmbedder struct {
	client *Client
	model  string
	dims   int
}

var _ inference.Embedder = (*OllamaEmbedder)(nil)

// NewEmbedder builds an OllamaEmbedder from $OLLAMA_EMBED_MODEL. If empty,
// Embed and EmbedBatch fail closed with inference.ErrNotConfigured.
func NewEmbedder(client *Client) *OllamaEmbedder {
	return &OllamaEmbedder{client: client, model: strings.TrimSpace(os.Getenv("OLLAMA_EMBED_MODEL")), dims: defaultEmbedDims}
}

// NewEmbedderForModel builds an OllamaEmbedder pinned to an explicit model ID.
func NewEmbedderForModel(client *Client, model string) *OllamaEmbedder {
	return &OllamaEmbedder{client: client, model: strings.TrimSpace(model), dims: defaultEmbedDims}
}

// Dimensions reports the embedding vector length.
func (e *OllamaEmbedder) Dimensions() int { return e.dims }

type embedRequest struct {
	Model string `json:"model"`
	Input string `json:"input"`
}

type embedResponse struct {
	Embeddings [][]float32 `json:"embeddings"`
}

// Embed returns the embedding vector for text.
func (e *OllamaEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	if text == "" {
		return nil, inference.ErrEmptyInput
	}
	if strings.TrimSpace(e.model) == "" {
		return nil, fmt.Errorf("%w: embedding model is not configured (set roles.embed.model in config/ai-providers.yaml or OLLAMA_EMBED_MODEL)", inference.ErrNotConfigured)
	}
	var out embedResponse
	if err := e.client.postJSON(ctx, "/api/embed", embedRequest{Model: e.model, Input: text}, &out); err != nil {
		return nil, err
	}
	if len(out.Embeddings) == 0 {
		return nil, fmt.Errorf("ollama: empty embeddings for model %s", e.model)
	}
	return out.Embeddings[0], nil
}

// batchEmbedRequest sends multiple inputs in one /api/embed call.
type batchEmbedRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

// EmbedBatch returns embeddings for texts in one call (input as array). Order
// matches the input; the response must contain exactly len(texts) vectors.
func (e *OllamaEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	for _, t := range texts {
		if t == "" {
			return nil, inference.ErrEmptyInput
		}
	}
	if strings.TrimSpace(e.model) == "" {
		return nil, fmt.Errorf("%w: embedding model is not configured (set roles.embed.model in config/ai-providers.yaml or OLLAMA_EMBED_MODEL)", inference.ErrNotConfigured)
	}
	var out embedResponse
	if err := e.client.postJSON(ctx, "/api/embed", batchEmbedRequest{Model: e.model, Input: texts}, &out); err != nil {
		return nil, err
	}
	if len(out.Embeddings) != len(texts) {
		return nil, fmt.Errorf("ollama: batch embeddings count %d != inputs %d (model %s)", len(out.Embeddings), len(texts), e.model)
	}
	return out.Embeddings, nil
}
