// Package inference defines the domain ports for local model inference.
//
// These interfaces isolate the domain from any concrete inference backend
// (e.g. Ollama). Implementations live in internal/infra and are wired in the
// composition root; the domain depends only on these abstractions
// (Dependency Inversion). Nothing here imports internal/infra or internal/app.
package inference

import (
	"context"
	"errors"
)

// ErrEmptyInput is returned when an inference call receives empty input.
var ErrEmptyInput = errors.New("inference: empty input")

// Embedder converts text into an embedding vector, used by RAG indexing and
// semantic search. Implementations are expected to run locally (e.g. Ollama
// with embeddinggemma) so no text leaves the host.
type Embedder interface {
	// Embed returns the embedding vector for text. It must return ErrEmptyInput
	// when text is empty. The returned slice has length Dimensions().
	Embed(ctx context.Context, text string) ([]float32, error)

	// EmbedBatch returns embedding vectors for texts, in the same order, in a
	// single backend call. An empty slice returns (nil, nil). It enables
	// high-throughput indexing (one call per batch instead of per item), which is
	// essential under fleet concurrency on a single-slot embedding backend.
	EmbedBatch(ctx context.Context, texts []string) ([][]float32, error)

	// Dimensions reports the embedding vector length (e.g. 768 for
	// embeddinggemma).
	Dimensions() int
}

// CompletionRequest is a single local-inference request.
type CompletionRequest struct {
	// System is an optional system prompt.
	System string
	// Prompt is the user prompt. Required.
	Prompt string
	// MaxTokens caps the response length. Zero means the backend default.
	MaxTokens int
	// Temperature controls sampling randomness. A nil pointer means the backend
	// default; a non-nil value (e.g. 0) forces deterministic sampling. A pointer
	// is used so an explicit 0 is distinguishable from "unset" (CD-770).
	Temperature *float64
	// Seed pins the RNG for reproducible output when the backend supports it
	// (e.g. Ollama). nil means unset (CD-770).
	Seed *int
	// TopP is the nucleus sampling limit and TopK the pool size of the sampling. nil means the backend default.
	// A model family can name a sampling to use (for example the Gemma 4 family: temperature 1.0, top_p 0.95, top_k 64).
	TopP *float64
	TopK *int
	// Model overrides the default model for this request. Empty = backend default.
	Model string
}

// LocalInference runs token-heavy but low-complexity tasks (summarisation,
// classification) on a local LLM to save tokens on the primary model.
type LocalInference interface {
	// Complete returns the model completion for req. It must return
	// ErrEmptyInput when req.Prompt is empty.
	Complete(ctx context.Context, req CompletionRequest) (string, error)
}
