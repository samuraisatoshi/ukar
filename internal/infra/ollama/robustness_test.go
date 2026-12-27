package ollama_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

// newServerClient points a fresh Client at srv via $OLLAMA_URL (the seam
// NewClient reads), so unit tests never need a live Ollama server.
func newServerClient(t *testing.T, srv *httptest.Server) *ollama.Client {
	t.Helper()
	t.Setenv("OLLAMA_URL", srv.URL)
	return ollama.NewClient()
}

// TestCompleteEmptyResponseIsError verifies a 200 with an empty "response"
// field yields an explicit error rather than ("", nil) (CD-097 fix #1).
func TestCompleteEmptyResponseIsError(t *testing.T) {
	t.Setenv("OLLAMA_SIMPLE_MODEL", "test-model")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"response":""}`))
	}))
	defer srv.Close()

	li := ollama.NewLocalInference(newServerClient(t, srv))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	out, err := li.Complete(ctx, inference.CompletionRequest{Prompt: "hi"})
	if err == nil {
		t.Fatalf("want error for empty response, got out=%q err=nil", out)
	}
	if out != "" {
		t.Errorf("want empty output on error, got %q", out)
	}
	if !strings.Contains(err.Error(), "empty response") {
		t.Errorf("error should mention 'empty response', got %v", err)
	}
}

// TestPostJSONNon200IncludesBodySnippet verifies that on a non-200 the bounded
// body snippet (e.g. an Ollama "model not found" message) is surfaced in the
// returned error, exercised via Complete -> postJSON (CD-097 fix #2).
func TestPostJSONNon200IncludesBodySnippet(t *testing.T) {
	t.Setenv("OLLAMA_SIMPLE_MODEL", "test-model")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"model x not found"}`))
	}))
	defer srv.Close()

	li := ollama.NewLocalInference(newServerClient(t, srv))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := li.Complete(ctx, inference.CompletionRequest{Prompt: "hi"})
	if err == nil {
		t.Fatal("want error for non-200 response, got nil")
	}
	if !strings.Contains(err.Error(), "model x not found") {
		t.Errorf("error should include body snippet 'model x not found', got %v", err)
	}
	if !strings.Contains(err.Error(), "404") {
		t.Errorf("error should include status 404, got %v", err)
	}
}

func TestNewLocalInferenceUnconfiguredFailsClosed(t *testing.T) {
	t.Setenv("OLLAMA_SIMPLE_MODEL", "")
	t.Setenv("OLLAMA_URL", "http://127.0.0.1:1")
	li := ollama.NewLocalInference(ollama.NewClient())
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	out, err := li.Complete(ctx, inference.CompletionRequest{Prompt: "hi"})
	if !errors.Is(err, inference.ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured, got out=%q err=%v", out, err)
	}
}
