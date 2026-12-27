package ollama_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
	"context"
)

// captureGenerateRequest decodes the /api/generate body into a map so tests can
// inspect individual fields without depending on the unexported generateRequest type.
func captureGenerateRequest(t *testing.T, handler func(body map[string]any)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("captureGenerateRequest: read body: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("captureGenerateRequest: unmarshal: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		handler(body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"response":"ok"}`))
	}))
}

// TestKeepAliveDefault asserts that when OLLAMA_KEEP_ALIVE is unset the JSON
// payload sent to /api/generate contains keep_alive="10m".
func TestKeepAliveDefault(t *testing.T) {
	t.Setenv("OLLAMA_KEEP_ALIVE", "") // ensure unset
	t.Setenv("OLLAMA_SIMPLE_MODEL", "test-model")

	var got string
	srv := captureGenerateRequest(t, func(body map[string]any) {
		v, _ := body["keep_alive"].(string)
		got = v
	})
	defer srv.Close()

	li := ollama.NewLocalInference(newServerClient(t, srv))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := li.Complete(ctx, inference.CompletionRequest{Prompt: "ping"}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got != "10m" {
		t.Errorf("keep_alive = %q, want %q", got, "10m")
	}
}

// TestKeepAliveEnvOverride asserts that OLLAMA_KEEP_ALIVE overrides the default
// and the overridden value reaches the /api/generate payload.
func TestKeepAliveEnvOverride(t *testing.T) {
	t.Setenv("OLLAMA_KEEP_ALIVE", "30m")
	t.Setenv("OLLAMA_SIMPLE_MODEL", "test-model")

	var got string
	srv := captureGenerateRequest(t, func(body map[string]any) {
		v, _ := body["keep_alive"].(string)
		got = v
	})
	defer srv.Close()

	li := ollama.NewLocalInference(newServerClient(t, srv))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := li.Complete(ctx, inference.CompletionRequest{Prompt: "ping"}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got != "30m" {
		t.Errorf("keep_alive = %q, want %q", got, "30m")
	}
}
