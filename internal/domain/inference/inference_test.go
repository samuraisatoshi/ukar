package inference_test

import (
	"context"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// fakeEmbedder is an in-memory Embedder used to verify the port contract
// without any external backend.
type fakeEmbedder struct{ dims int }

func (f fakeEmbedder) Dimensions() int { return f.dims }

func (f fakeEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		v, err := f.Embed(ctx, t)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func (f fakeEmbedder) Embed(_ context.Context, text string) ([]float32, error) {
	if text == "" {
		return nil, inference.ErrEmptyInput
	}
	v := make([]float32, f.dims)
	for i := range v {
		v[i] = float32((int(text[i%len(text)]) + i) % 7)
	}
	return v, nil
}

func TestEmbedderContract(t *testing.T) {
	var e inference.Embedder = fakeEmbedder{dims: 768}

	if got := e.Dimensions(); got != 768 {
		t.Fatalf("Dimensions = %d, want 768", got)
	}

	v, err := e.Embed(context.Background(), "hello")
	if err != nil {
		t.Fatalf("Embed: unexpected error %v", err)
	}
	if len(v) != 768 {
		t.Fatalf("vector length = %d, want 768", len(v))
	}

	if _, err := e.Embed(context.Background(), ""); err != inference.ErrEmptyInput {
		t.Fatalf("empty input error = %v, want ErrEmptyInput", err)
	}
}

// fakeLocalInference echoes the prompt, prefixing the system prompt when set.
type fakeLocalInference struct{}

func (fakeLocalInference) Complete(_ context.Context, req inference.CompletionRequest) (string, error) {
	if req.Prompt == "" {
		return "", inference.ErrEmptyInput
	}
	if req.System != "" {
		return "[" + req.System + "] " + req.Prompt, nil
	}
	return req.Prompt, nil
}

func TestLocalInferenceContract(t *testing.T) {
	var li inference.LocalInference = fakeLocalInference{}

	out, err := li.Complete(context.Background(), inference.CompletionRequest{Prompt: "summarise"})
	if err != nil {
		t.Fatalf("Complete: unexpected error %v", err)
	}
	if out != "summarise" {
		t.Fatalf("out = %q, want %q", out, "summarise")
	}

	out, err = li.Complete(context.Background(), inference.CompletionRequest{System: "be terse", Prompt: "x"})
	if err != nil || !strings.Contains(out, "be terse") {
		t.Fatalf("system prompt not applied: out=%q err=%v", out, err)
	}

	if _, err := li.Complete(context.Background(), inference.CompletionRequest{}); err != inference.ErrEmptyInput {
		t.Fatalf("empty prompt error = %v, want ErrEmptyInput", err)
	}
}
