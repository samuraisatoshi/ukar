package ollama_test

import (
	"context"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

func captureOptions(t *testing.T, req inference.CompletionRequest) map[string]any {
	t.Helper()
	var got map[string]any
	srv := captureGenerateRequest(t, func(body map[string]any) { got = body })
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := ollama.NewLocalInferenceForModel(newServerClient(t, srv), "m").Complete(ctx, req); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	opts, _ := got["options"].(map[string]any)
	return opts
}

// The sampling of a request reaches the options of /api/generate, together with the other options.
func TestCompleteSendsTopPAndTopK(t *testing.T) {
	temp, topP, topK, seed := 1.0, 0.95, 64, 7
	opts := captureOptions(t, inference.CompletionRequest{Prompt: "ping", MaxTokens: 100, Temperature: &temp, TopP: &topP, TopK: &topK, Seed: &seed})
	if opts["top_p"] != 0.95 || opts["top_k"] != float64(64) {
		t.Errorf("top_p = %v and top_k = %v, want 0.95 and 64", opts["top_p"], opts["top_k"])
	}
	if opts["temperature"] != 1.0 || opts["seed"] != float64(7) || opts["num_predict"] != float64(100) {
		t.Errorf("options = %v, want temperature 1, seed 7 and num_predict 100 as before", opts)
	}
}

// A request with no top_p and no top_k sends neither, so no existing caller changes.
func TestCompleteSendsNoTopPAndTopKWhenUnset(t *testing.T) {
	temp := 0.0
	opts := captureOptions(t, inference.CompletionRequest{Prompt: "ping", Temperature: &temp})
	for _, key := range []string{"top_p", "top_k"} {
		if v, present := opts[key]; present {
			t.Errorf("%s = %v was sent, want it absent", key, v)
		}
	}
}

// Only top_p or top_k alone is enough to create the options, and the other one stays absent.
func TestCompleteSendsTopKAlone(t *testing.T) {
	topK := 40
	opts := captureOptions(t, inference.CompletionRequest{Prompt: "ping", TopK: &topK})
	if opts["top_k"] != float64(40) {
		t.Errorf("top_k = %v, want 40", opts["top_k"])
	}
	if _, present := opts["top_p"]; present {
		t.Errorf("top_p was sent, want it absent")
	}
}
