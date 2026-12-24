package magnitude

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

func TestClientAndLocalInference(t *testing.T) {
	var gotAuth string
	var gotReq map[string]any
	models := []map[string]string{{"id": "mag-auto-model"}}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/inference/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": models})
		case "/inference/v1/chat/completions":
			_ = json.NewDecoder(r.Body).Decode(&gotReq)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"content": "hello from magnitude"}},
				},
			})
		case "/inference/v1/embeddings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"index": 1, "embedding": []float32{0.4, 0.5}},
					{"index": 0, "embedding": []float32{0.1, 0.2}},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewClientWithURL(srv.URL+"/inference/v1/", "secret-key")
	ctx := context.Background()

	if !client.Available(ctx) {
		t.Fatal("expected Magnitude Available() == true")
	}
	if gotAuth != "Bearer secret-key" {
		t.Fatalf("expected Bearer auth header, got %q", gotAuth)
	}

	temp := 0.2
	seed := 42
	li := NewLocalInferenceForModel(client, "")
	out, err := li.Complete(ctx, inference.CompletionRequest{
		System:      "sys prompt",
		Prompt:      "hello",
		MaxTokens:   128,
		Temperature: &temp,
		Seed:        &seed,
	})
	if err != nil {
		t.Fatalf("Complete auto-discover: %v", err)
	}
	if out != "hello from magnitude" {
		t.Fatalf("unexpected output: %q", out)
	}
	if gotReq["model"] != "mag-auto-model" {
		t.Fatalf("expected auto-discovered model, got %v", gotReq["model"])
	}
	if gotReq["temperature"] != 0.2 || gotReq["max_tokens"] != float64(128) || gotReq["seed"] != float64(42) {
		t.Fatalf("unexpected params: %+v", gotReq)
	}

	// Empty prompt rejected with ErrEmptyInput.
	if _, err := li.Complete(ctx, inference.CompletionRequest{Prompt: ""}); !errors.Is(err, inference.ErrEmptyInput) {
		t.Fatalf("expected ErrEmptyInput, got %v", err)
	}

	// Explicit override bypasses discovery.
	if _, err := li.Complete(ctx, inference.CompletionRequest{Model: "custom-id", Prompt: "hi"}); err != nil {
		t.Fatalf("Complete override: %v", err)
	}
	if gotReq["model"] != "custom-id" {
		t.Fatalf("expected custom-id, got %v", gotReq["model"])
	}

	// Empty models list yields actionable error.
	models = nil
	if _, err := li.Complete(ctx, inference.CompletionRequest{Prompt: "hi"}); err == nil || !strings.Contains(err.Error(), "MAGNITUDE_MODEL") {
		t.Fatalf("expected MAGNITUDE_MODEL hint error, got %v", err)
	}

	// Embedder orders output by response index.
	t.Setenv("MAGNITUDE_EMBED_MODEL", "mag-embed")
	emb := NewEmbedder(client)
	if emb.Dimensions() != 768 {
		t.Fatalf("expected 768 dims, got %d", emb.Dimensions())
	}
	vecs, err := emb.EmbedBatch(ctx, []string{"a", "b"})
	if err != nil {
		t.Fatalf("EmbedBatch: %v", err)
	}
	if vecs[0][0] != 0.1 || vecs[1][0] != 0.4 {
		t.Fatalf("unexpected embedding order: %+v", vecs)
	}
}

func TestLocalInference_Non200AndReasoningFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chat/completions" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"content": "", "reasoning_content": "thought answer"}},
				},
			})
			return
		}
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("upstream fail"))
	}))
	defer srv.Close()

	client := NewClientWithURL(srv.URL, "")
	li := NewLocalInferenceForModel(client, "m1")
	out, err := li.Complete(context.Background(), inference.CompletionRequest{Prompt: "p"})
	if err != nil || out != "thought answer" {
		t.Fatalf("expected reasoning_content fallback, got out=%q err=%v", out, err)
	}
	if _, err := client.ListModels(context.Background()); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected 502 error, got %v", err)
	}
}

func TestLocalInference_ReasoningEffortEnv(t *testing.T) {
	var gotReq map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotReq = nil
		_ = json.NewDecoder(r.Body).Decode(&gotReq)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": "ok"}},
			},
		})
	}))
	defer srv.Close()

	client := NewClientWithURL(srv.URL, "")

	// Omitted when unset.
	t.Setenv("MAGNITUDE_REASONING_EFFORT", "")
	t.Setenv("MAGNITUDE_SIMPLE_REASONING_EFFORT", "")
	if _, err := NewLocalInferenceForModel(client, "m1").Complete(context.Background(), inference.CompletionRequest{Prompt: "p"}); err != nil {
		t.Fatalf("unset Complete: %v", err)
	}
	if _, exists := gotReq["reasoning_effort"]; exists {
		t.Fatalf("expected reasoning_effort omitted when unset, got %+v", gotReq)
	}

	// Lowercased and sent when set.
	t.Setenv("MAGNITUDE_REASONING_EFFORT", "LOW")
	if _, err := NewReasoningInference(client).Complete(context.Background(), inference.CompletionRequest{Model: "m1", Prompt: "p"}); err != nil {
		t.Fatalf("reasoning effort Complete: %v", err)
	}
	if gotReq["reasoning_effort"] != "low" {
		t.Fatalf("expected reasoning_effort=low, got %v", gotReq["reasoning_effort"])
	}

	// Simple tier override takes precedence in NewLocalInference.
	t.Setenv("MAGNITUDE_SIMPLE_REASONING_EFFORT", "none")
	if _, err := NewLocalInference(client).Complete(context.Background(), inference.CompletionRequest{Model: "m1", Prompt: "p"}); err != nil {
		t.Fatalf("simple override Complete: %v", err)
	}
	if gotReq["reasoning_effort"] != "none" {
		t.Fatalf("expected reasoning_effort=none, got %v", gotReq["reasoning_effort"])
	}
}
