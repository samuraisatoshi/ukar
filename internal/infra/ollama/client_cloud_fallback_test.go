// CD-OLLAMA-CLOUD-FALLBACK: fallback local em limite de uso do cloud,
// cooldown memory, e preservação da regra sem-fallback para erros reais.
package ollama

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

func cloudEnv(t *testing.T, cloudURL, localURL, fallbackModel string) *Client {
	t.Helper()
	content := "API_KEY=sk-test-abc123\n"
	if fallbackModel != "" {
		content += "FALLBACK_MODEL=" + fallbackModel + "\n"
	}
	t.Setenv("UKAR_OLLAMA_CLOUD_FILE", writeCredFile(t, content))
	t.Setenv("UKAR_OLLAMA_CLOUD_URL", cloudURL)
	t.Setenv("OLLAMA_URL", localURL)
	return NewClient()
}

func TestComplete_CloudLimit_FallsBackLocalOnceAndCoolsDown(t *testing.T) {
	var cloudHits, localHits atomic.Int32
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cloudHits.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"usage limit reached"}`))
	}))
	defer cloud.Close()
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		localHits.Add(1)
		_, _ = w.Write([]byte(`{"response":"ok-local"}`))
	}))
	defer local.Close()

	c := cloudEnv(t, cloud.URL, local.URL, "llama3.2")
	li := &OllamaLocalInference{client: c, model: "gpt-oss:120b-cloud"}

	got, err := li.Complete(context.Background(), inference.CompletionRequest{Prompt: "p"})
	if err != nil || got != "ok-local" {
		t.Fatalf("429 no cloud deve cair no local: got=%q err=%v", got, err)
	}
	if cloudHits.Load() != 1 || localHits.Load() != 1 {
		t.Fatalf("esperado 1 hit cloud + 1 hit local, got cloud=%d local=%d", cloudHits.Load(), localHits.Load())
	}
	// cooldown memory: próxima chamada -cloud nem toca o cloud
	if until, cooling := c.cloud.coolingState(); !cooling || time.Until(until) > 3*time.Minute {
		t.Fatalf("cooldown deveria estar armado com Retry-After=120s, got until=%v cooling=%v", until, cooling)
	}
	got2, err := li.Complete(context.Background(), inference.CompletionRequest{Prompt: "p"})
	if err != nil || got2 != "ok-local" {
		t.Fatalf("durante cooldown deve ir direto ao local: %q %v", got2, err)
	}
	if cloudHits.Load() != 1 {
		t.Fatalf("durante cooldown o cloud NÃO pode receber request, hits=%d", cloudHits.Load())
	}
	if localHits.Load() != 2 {
		t.Fatalf("segunda chamada deveria usar o local, hits=%d", localHits.Load())
	}
}

func TestComplete_CloudNonLimitError_NoFallback(t *testing.T) {
	var localHits atomic.Int32
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"model not found"}`))
	}))
	defer cloud.Close()
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		localHits.Add(1)
		_, _ = w.Write([]byte(`{"response":"nunca"}`))
	}))
	defer local.Close()

	c := cloudEnv(t, cloud.URL, local.URL, "")
	li := &OllamaLocalInference{client: c, model: "x-cloud"}
	_, err := li.Complete(context.Background(), inference.CompletionRequest{Prompt: "p"})
	if err == nil || !strings.Contains(err.Error(), "model not found") {
		t.Fatalf("erro não-limite deve propagar sem fallback: %v", err)
	}
	if localHits.Load() != 0 {
		t.Fatal("erro não-limite NÃO pode cair no local")
	}
	if _, cooling := c.cloud.coolingState(); cooling {
		t.Fatal("erro não-limite não arma cooldown")
	}
}

func TestAsLimitError_Classification(t *testing.T) {
	if _, ok := AsLimitError(&statusError{status: 429, msg: "x"}); !ok {
		t.Fatal("429 é limite")
	}
	if d, ok := AsLimitError(&statusError{status: 429, retryAfter: 2 * time.Minute, msg: "x"}); !ok || d != 2*time.Minute {
		t.Fatal("Retry-After deve ser respeitado")
	}
	if d, ok := AsLimitError(&statusError{status: 403, msg: "weekly usage limit exceeded"}); !ok || d != defaultCloudCooldown {
		t.Fatal("body de quota em 4xx é limite com cooldown default")
	}
	if _, ok := AsLimitError(&statusError{status: 404, msg: "model not found"}); ok {
		t.Fatal("404 sem wording de quota não é limite")
	}
}

func TestForModel_FallbackModelDefaultsToStrippedName(t *testing.T) {
	t.Setenv("UKAR_OLLAMA_CLOUD_FILE", writeCredFile(t, "API_KEY=sk-test-abc123"))
	c := NewClient()
	c.cloud.StartCooldown(time.Minute)
	cl, model, err := c.ForModel("granite4.1:30b-cloud")
	if err != nil || cl != c || model != "granite4.1:30b" {
		t.Fatalf("em cooldown sem FALLBACK_MODEL deve usar o nome sem sufixo no local: %v %q %v", cl, model, err)
	}
}
