package inference

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
)

func stubGeminiRetryTimers(t *testing.T) *[]time.Duration {
	t.Helper()
	var slept []time.Duration
	prevSleep, prevJitter := geminiSleepFn, geminiJitterFn
	geminiJitterFn = func(time.Duration) time.Duration { return 0 }
	geminiSleepFn = func(ctx context.Context, d time.Duration) error {
		slept = append(slept, d)
		return ctx.Err()
	}
	t.Cleanup(func() {
		geminiSleepFn = prevSleep
		geminiJitterFn = prevJitter
	})
	return &slept
}

func TestGeminiAPIEmbedder_RetryInfoAndRetryAfterBackoff(t *testing.T) {
	slept := stubGeminiRetryTimers(t)
	var batchAttempts atomic.Int32
	var singleAttempts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ":batchEmbedContents"):
			if batchAttempts.Add(1) == 1 {
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"code":429,"status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"44s"}]}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"embeddings": []map[string]any{{"values": []float32{3, 4}}, {"values": []float32{3, 4}}},
			})
		case strings.HasSuffix(r.URL.Path, ":embedContent"):
			if singleAttempts.Add(1) == 1 {
				w.Header().Set("Retry-After", "7")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`temporarily unavailable`))
				return
			}
			_, _ = w.Write([]byte(`{"embedding":{"values":[3,4]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	t.Setenv("TEST_GEM_RETRY_KEY", "gem-secret-retry")
	emb := NewGeminiAPIEmbedder("gemini-api", domaininference.ProviderConfig{
		Kind:      domaininference.ProviderGeminiAPI,
		BaseURL:   srv.URL,
		APIKeyEnv: "TEST_GEM_RETRY_KEY",
	}, "gemini-embedding-001")

	vecs, err := emb.EmbedBatch(context.Background(), []string{"a", "b"})
	if err != nil || len(vecs) != 2 {
		t.Fatalf("EmbedBatch retry failed: vecs=%d err=%v", len(vecs), err)
	}
	if len(*slept) != 1 || (*slept)[0] != 44*time.Second {
		t.Fatalf("expected 44s RetryInfo sleep, got %v", *slept)
	}

	vec, err := emb.Embed(context.Background(), "hello")
	if err != nil || len(vec) != 2 {
		t.Fatalf("Embed retry failed: vec=%v err=%v", vec, err)
	}
	if len(*slept) != 2 || (*slept)[1] != 7*time.Second {
		t.Fatalf("expected 7s Retry-After sleep, got %v", *slept)
	}
}

func TestGeminiAPIEmbedder_RetryRespectsContextCancel(t *testing.T) {
	prevSleep, prevJitter := geminiSleepFn, geminiJitterFn
	geminiJitterFn = func(time.Duration) time.Duration { return 0 }
	geminiSleepFn = sleepWithContext
	t.Cleanup(func() {
		geminiSleepFn = prevSleep
		geminiJitterFn = prevJitter
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"details":[{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"44s"}]}}`))
	}))
	defer srv.Close()

	t.Setenv("TEST_GEM_CANCEL_KEY", "gem-secret-cancel")
	emb := NewGeminiAPIEmbedder("gemini-api", domaininference.ProviderConfig{
		Kind:      domaininference.ProviderGeminiAPI,
		BaseURL:   srv.URL,
		APIKeyEnv: "TEST_GEM_CANCEL_KEY",
	}, "gemini-embedding-001")

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	_, err := emb.Embed(ctx, "hello")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded during retry backoff, got %v", err)
	}
}
