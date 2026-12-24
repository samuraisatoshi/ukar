package ollama_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

func completeWithAnswer(t *testing.T, body string, maxTokens int) (string, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return ollama.NewLocalInferenceForModel(newServerClient(t, srv), "gemma4:12b-mlx").Complete(ctx, inference.CompletionRequest{Prompt: "ping", MaxTokens: maxTokens})
}

// A thinking model can spend the whole budget on reasoning. The error says so and names the budget.
func TestCompleteSaysWhenTheBudgetEndedInTheReasoning(t *testing.T) {
	_, err := completeWithAnswer(t, `{"response":"","thinking":"The user wants me to decide","done_reason":"length"}`, 4096)
	if err == nil {
		t.Fatal("want an error for an empty answer")
	}
	for _, want := range []string{"gemma4:12b-mlx", "whole token budget", "4096", "27 characters of reasoning"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not hold %q", err, want)
		}
	}
}

// An empty answer for another reason keeps the old message.
func TestCompleteKeepsTheEmptyResponseMessageForOtherReasons(t *testing.T) {
	_, err := completeWithAnswer(t, `{"response":"","done_reason":"stop"}`, 256)
	if err == nil || !strings.Contains(err.Error(), "returned empty response") || strings.Contains(err.Error(), "token budget") {
		t.Fatalf("error = %v, want the empty response message", err)
	}
}

// The reasoning is never part of the answer.
func TestCompleteNeverReturnsTheReasoning(t *testing.T) {
	got, err := completeWithAnswer(t, `{"response":"the answer","thinking":"secret reasoning","done_reason":"stop"}`, 4096)
	if err != nil || got != "the answer" {
		t.Fatalf("got %q, %v, want the answer only", got, err)
	}
}
