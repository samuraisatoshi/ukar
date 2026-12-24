package magnitude

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

const defaultEmbedDims = 768

// Embedder implements inference.Embedder via Magnitude's OpenAI-compatible
// POST /embeddings endpoint.
type Embedder struct {
	client *Client
	model  string
	dims   int
}

var _ inference.Embedder = (*Embedder)(nil)

// NewEmbedder reads $MAGNITUDE_EMBED_MODEL and defaults Dimensions() to 768.
func NewEmbedder(client *Client) *Embedder {
	return &Embedder{
		client: client,
		model:  strings.TrimSpace(os.Getenv("MAGNITUDE_EMBED_MODEL")),
		dims:   defaultEmbedDims,
	}
}

// Dimensions reports the configured embedding vector length.
func (e *Embedder) Dimensions() int {
	return e.dims
}

type embeddingsRequest struct {
	Model string `json:"model"`
	Input any    `json:"input"`
}

type embeddingsResponse struct {
	Data []struct {
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

// Embed returns the embedding vector for text.
func (e *Embedder) Embed(ctx context.Context, text string) ([]float32, error) {
	if text == "" {
		return nil, inference.ErrEmptyInput
	}
	vecs, err := e.EmbedBatch(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	return vecs[0], nil
}

// EmbedBatch returns embedding vectors for texts in input order.
func (e *Embedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	for _, t := range texts {
		if t == "" {
			return nil, inference.ErrEmptyInput
		}
	}
	model := e.model
	if model == "" {
		return nil, errors.New("magnitude: no embedding model configured; set MAGNITUDE_EMBED_MODEL")
	}
	var out embeddingsResponse
	if err := e.client.postJSON(ctx, "/embeddings", embeddingsRequest{Model: model, Input: texts}, &out); err != nil {
		return nil, err
	}
	if len(out.Data) != len(texts) {
		return nil, fmt.Errorf("magnitude: embeddings count %d != inputs %d (model %s)", len(out.Data), len(texts), model)
	}
	res := make([][]float32, len(texts))
	for i, d := range out.Data {
		idx := d.Index
		if idx < 0 || idx >= len(texts) {
			idx = i
		}
		res[idx] = d.Embedding
	}
	return res, nil
}
