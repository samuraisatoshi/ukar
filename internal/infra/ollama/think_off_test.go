package ollama_test

import (
	"context"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

// completeAndCapture runs one Complete call against a fake server and gives the JSON body that the server got.
func completeAndCapture(t *testing.T, build func(c *ollama.Client) *ollama.OllamaLocalInference, req inference.CompletionRequest) map[string]any {
	t.Helper()
	var got map[string]any
	srv := captureGenerateRequest(t, func(body map[string]any) { got = body })
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := build(newServerClient(t, srv)).Complete(ctx, req); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	return got
}

// The new constructor turns the reasoning off and keeps the model and the options.
func TestNewLocalInferenceForModelNoThinkSendsThinkFalse(t *testing.T) {
	temp, seed := 0.0, 7
	got := completeAndCapture(t, func(c *ollama.Client) *ollama.OllamaLocalInference {
		return ollama.NewLocalInferenceForModelNoThink(c, "gemma4:12b-mlx")
	}, inference.CompletionRequest{Prompt: "ping", MaxTokens: 8, Temperature: &temp, Seed: &seed})
	if think, ok := got["think"].(bool); !ok || think {
		t.Errorf("think = %v (present %v), want the boolean false", got["think"], ok)
	}
	if got["model"] != "gemma4:12b-mlx" {
		t.Errorf("model = %v, want gemma4:12b-mlx", got["model"])
	}
	opts, _ := got["options"].(map[string]any)
	if opts["num_predict"] != float64(8) || opts["seed"] != float64(7) {
		t.Errorf("options = %v, want num_predict 8 and seed 7", opts)
	}
	if temp, present := opts["temperature"]; !present || temp != float64(0) {
		t.Errorf("temperature = %v (present %v), want an explicit 0", temp, present)
	}
}

// The other constructors send no think field, so no existing caller changes.
func TestOtherConstructorsSendNoThinkField(t *testing.T) {
	t.Setenv("OLLAMA_SIMPLE_MODEL", "test-model")
	builders := map[string]func(c *ollama.Client) *ollama.OllamaLocalInference{
		"NewLocalInference": func(c *ollama.Client) *ollama.OllamaLocalInference { return ollama.NewLocalInference(c) },
		// NewReasoningInference is not listed: its default model is a cloud model and needs a credential file.
		"NewLocalInferenceForModel": func(c *ollama.Client) *ollama.OllamaLocalInference { return ollama.NewLocalInferenceForModel(c, "m") },
		"NewLocalInferenceForModelWithCtx": func(c *ollama.Client) *ollama.OllamaLocalInference {
			return ollama.NewLocalInferenceForModelWithCtx(c, "m", 2048)
		},
	}
	for name, build := range builders {
		t.Run(name, func(t *testing.T) {
			got := completeAndCapture(t, build, inference.CompletionRequest{Prompt: "ping"})
			if _, present := got["think"]; present {
				t.Errorf("%s sent the think field %v, want no think field", name, got["think"])
			}
		})
	}
}
