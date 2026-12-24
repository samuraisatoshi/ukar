package ollama

import (
	"context"
	"fmt"
	"os"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

const (
	defaultEmbedModel = "embeddinggemma-2:latest"
	defaultEmbedDims  = 768
)

// OllamaEmbedder implements inference.Embedder via Ollama's /api/embed.
type OllamaEmbedder struct {
	client *Client
	model  string
	dims   int
}

var _ inference.Embedder = (*OllamaEmbedder)(nil)

// NewEmbedder builds an OllamaEmbedder. Model falls back to
// $OLLAMA_EMBED_MODEL, then embeddinggemma-2:latest (768 dims).
func NewEmbedder(client *Client) *OllamaEmbedder {
	model := os.Getenv("OLLAMA_EMBED_MODEL")
	if model == "" {
		model = defaultEmbedModel
	}
	return &OllamaEmbedder{client: client, model: model, dims: defaultEmbedDims}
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
	var out embedResponse
	if err := e.client.postJSON(ctx, "/api/embed", batchEmbedRequest{Model: e.model, Input: texts}, &out); err != nil {
		return nil, err
	}
	if len(out.Embeddings) != len(texts) {
		return nil, fmt.Errorf("ollama: batch embeddings count %d != inputs %d (model %s)", len(out.Embeddings), len(texts), e.model)
	}
	return out.Embeddings, nil
}
