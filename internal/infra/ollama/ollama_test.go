package ollama_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

// newClientOrSkip returns a Client, skipping the test when Ollama is absent.
func newClientOrSkip(t *testing.T) *ollama.Client {
	t.Helper()
	c := ollama.NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if !c.Available(ctx) {
		t.Skip("ollama not available — skipping integration test")
	}
	return c
}

func TestOllamaEmbedderIntegration(t *testing.T) {
	if testing.Short() || os.Getenv("OLLAMA_EMBED_MODEL") == "" {
		t.Skip("skipping live Ollama embedder integration test (requires -short=false and OLLAMA_EMBED_MODEL)")
	}
	c := newClientOrSkip(t)
	var e inference.Embedder = ollama.NewEmbedder(c)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	v, err := e.Embed(ctx, "ukar-core embedding test")
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if len(v) != e.Dimensions() {
		t.Fatalf("vector length = %d, want %d", len(v), e.Dimensions())
	}

	if _, err := e.Embed(ctx, ""); err != inference.ErrEmptyInput {
		t.Fatalf("empty input error = %v, want ErrEmptyInput", err)
	}
}

func TestOllamaLocalInferenceIntegration(t *testing.T) {
	if testing.Short() || os.Getenv("OLLAMA_SIMPLE_MODEL") == "" {
		t.Skip("skipping live Ollama inference integration test (requires -short=false and OLLAMA_SIMPLE_MODEL)")
	}
	c := newClientOrSkip(t)
	var li inference.LocalInference = ollama.NewLocalInference(c)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	out, err := li.Complete(ctx, inference.CompletionRequest{
		Prompt:    "Reply with the single word: ok",
		MaxTokens: 10,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if out == "" {
		t.Fatal("empty completion")
	}

	if _, err := li.Complete(ctx, inference.CompletionRequest{}); err != inference.ErrEmptyInput {
		t.Fatalf("empty prompt error = %v, want ErrEmptyInput", err)
	}
}
