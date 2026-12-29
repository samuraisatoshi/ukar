package inference

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
)

func TestOllamaCloudInferenceAndEmbedder(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		switch r.URL.Path {
		case "/api/chat":
			_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"cloud-ok"}}`))
		case "/api/embed":
			_, _ = w.Write([]byte(`{"embeddings":[[0.1,0.2,0.3]]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	t.Setenv("TEST_OLLAMA_CLOUD_KEY", "ol-secret-999")
	prov := domaininference.ProviderConfig{
		Kind:      domaininference.ProviderOllamaCloud,
		BaseURL:   srv.URL,
		APIKeyEnv: "TEST_OLLAMA_CLOUD_KEY",
	}

	inf := NewOllamaCloudInference("ollama-cloud", prov, "cloud-m-cloud", true)
	out, err := inf.Complete(context.Background(), domaininference.CompletionRequest{System: "sys", Prompt: "hi"})
	if err != nil {
		t.Fatalf("ollama cloud chat failed: %v", err)
	}
	if out != "cloud-ok" || gotPath != "/api/chat" || gotAuth != "Bearer ol-secret-999" {
		t.Fatalf("unexpected chat result out=%q path=%q auth=%q", out, gotPath, gotAuth)
	}
	if gotBody["model"] != "cloud-m" || gotBody["think"] != false {
		t.Fatalf("expected stripped model and think=false, got %+v", gotBody)
	}

	emb := NewOllamaCloudEmbedder("ollama-cloud", prov, "emb-m")
	vec, err := emb.Embed(context.Background(), "hello")
	if err != nil || len(vec) != 3 || gotPath != "/api/embed" || gotAuth != "Bearer ol-secret-999" {
		t.Fatalf("unexpected embed vec=%v path=%q auth=%q err=%v", vec, gotPath, gotAuth, err)
	}

	// Missing key fails closed.
	t.Setenv("TEST_OLLAMA_CLOUD_KEY", "")
	t.Setenv("OLLAMA_API_KEY", "")
	t.Setenv("UKAR_OLLAMA_CLOUD_FILE", filepath.Join(t.TempDir(), "absent"))
	if _, err := inf.Complete(context.Background(), domaininference.CompletionRequest{Prompt: "hi"}); !errors.Is(err, domaininference.ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured without key, got %v", err)
	}
}

func TestXAIResponsesInference_NativeProtocolAndMasking(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Query().Get("fail") == "1" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`bad key xai-super-secret`))
			return
		}
		_, _ = w.Write([]byte(`{"output":[{"type":"message","content":[{"type":"output_text","text":"grok-ok"}]}]}`))
	}))
	defer srv.Close()

	t.Setenv("TEST_XAI_KEY", "xai-super-secret")
	prov := domaininference.ProviderConfig{
		Kind:      domaininference.ProviderXAIResponses,
		BaseURL:   srv.URL,
		APIKeyEnv: "TEST_XAI_KEY",
	}
	inf := NewXAIResponsesInference("grok-bot", prov, "grok-4")
	out, err := inf.Complete(context.Background(), domaininference.CompletionRequest{System: "sys", Prompt: "hello"})
	if err != nil || out != "grok-ok" || gotPath != "/v1/responses" || gotAuth != "Bearer xai-super-secret" {
		t.Fatalf("unexpected xai result out=%q path=%q auth=%q err=%v", out, gotPath, gotAuth, err)
	}

	t.Setenv("TEST_XAI_KEY", "xai-super-secret")
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`bad key xai-super-secret`))
	}))
	defer failSrv.Close()
	infErr := NewXAIResponsesInference("grok-bot", domaininference.ProviderConfig{
		Kind:      domaininference.ProviderXAIResponses,
		BaseURL:   failSrv.URL,
		APIKeyEnv: "TEST_XAI_KEY",
	}, "grok-4")
	if _, err := infErr.Complete(context.Background(), domaininference.CompletionRequest{Prompt: "hello"}); err == nil || strings.Contains(err.Error(), "xai-super-secret") {
		t.Fatalf("error must mask secret, got: %v", err)
	}
}

func TestOpenCodeZenInference_RoutesAllFourProtocols(t *testing.T) {
	paths := []string{}
	headers := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		headers[r.URL.Path] = r.Header.Get("x-api-key") + "|" + r.Header.Get("x-goog-api-key") + "|" + r.Header.Get("Authorization")
		switch {
		case r.URL.Path == "/messages":
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"anth-ok"}]}`))
		case r.URL.Path == "/responses":
			_, _ = w.Write([]byte(`{"output_text":"resp-ok"}`))
		case strings.HasSuffix(r.URL.Path, ":generateContent"):
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"gem-ok"}]}}]}`))
		case r.URL.Path == "/chat/completions":
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"chat-ok"}}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	t.Setenv("TEST_OPENCODE_KEY", "oc-key-42")
	prov := domaininference.ProviderConfig{
		Kind:      domaininference.ProviderOpenCodeZen,
		BaseURL:   srv.URL,
		APIKeyEnv: "TEST_OPENCODE_KEY",
		Protocol:  "auto",
	}

	cases := []struct {
		model    string
		wantOut  string
		wantPath string
	}{
		{"claude-test-model", "anth-ok", "/messages"},
		{"gpt-5-test", "resp-ok", "/responses"},
		{"gemini-test-model", "gem-ok", "/v1beta/models/gemini-test-model:generateContent"},
		{"kimi-k2.5", "chat-ok", "/chat/completions"},
	}
	for _, tc := range cases {
		inf := NewOpenCodeZenInference("opencode-api", prov, tc.model)
		out, err := inf.Complete(context.Background(), domaininference.CompletionRequest{Prompt: "ping"})
		if err != nil || out != tc.wantOut {
			t.Fatalf("model %s: got (%q, %v), want (%q, nil)", tc.model, out, err, tc.wantOut)
		}
		if headers[tc.wantPath] == "" {
			t.Fatalf("model %s did not hit %s (paths=%v)", tc.model, tc.wantPath, paths)
		}
	}
}

func TestGeminiAPIInferenceAndEmbedder(t *testing.T) {
	var singleDims float64
	var batchSizes []int
	var batchModel string
	var batchDims float64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "gem-key-7" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		switch {
		case strings.HasSuffix(r.URL.Path, ":generateContent"):
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"gemini-ok"}]}}]}`))
		case strings.HasSuffix(r.URL.Path, ":embedContent"):
			var req map[string]any
			_ = json.Unmarshal(raw, &req)
			if d, ok := req["outputDimensionality"].(float64); ok {
				singleDims = d
			}
			_, _ = w.Write([]byte(`{"embedding":{"values":[3.0,4.0]}}`))
		case strings.HasSuffix(r.URL.Path, ":batchEmbedContents"):
			var req struct {
				Requests []struct {
					Model                string  `json:"model"`
					OutputDimensionality float64 `json:"outputDimensionality"`
				} `json:"requests"`
			}
			_ = json.Unmarshal(raw, &req)
			batchSizes = append(batchSizes, len(req.Requests))
			if len(req.Requests) > 0 {
				batchModel = req.Requests[0].Model
				batchDims = req.Requests[0].OutputDimensionality
			}
			embs := make([]map[string]any, len(req.Requests))
			for i := range req.Requests {
				embs[i] = map[string]any{"values": []float32{3.0, 4.0}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": embs})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	t.Setenv("TEST_GEM_KEY", "gem-key-7")
	prov := domaininference.ProviderConfig{
		Kind:      domaininference.ProviderGeminiAPI,
		BaseURL:   srv.URL,
		APIKeyEnv: "TEST_GEM_KEY",
	}
	inf := NewGeminiAPIInference("gemini-api", prov, "gem-model")
	out, err := inf.Complete(context.Background(), domaininference.CompletionRequest{Prompt: "hi"})
	if err != nil || out != "gemini-ok" {
		t.Fatalf("gemini generate failed: out=%q err=%v", out, err)
	}
	emb := NewGeminiAPIEmbedder("gemini-api", prov, "gemini-embedding-001")
	vec, err := emb.Embed(context.Background(), "hi")
	if err != nil || len(vec) != 2 {
		t.Fatalf("gemini embed failed: vec=%v err=%v", vec, err)
	}
	if singleDims != 768 {
		t.Fatalf("embedContent outputDimensionality = %v, want 768", singleDims)
	}
	if vec[0] < 0.599 || vec[0] > 0.601 || vec[1] < 0.799 || vec[1] > 0.801 {
		t.Fatalf("expected L2-normalized [0.6 0.8], got %v", vec)
	}

	// Verify batchEmbedContents sub-batches >100 inputs (125 -> 100 + 25).
	texts := make([]string, 125)
	for i := range texts {
		texts[i] = "chunk"
	}
	vecs, err := emb.EmbedBatch(context.Background(), texts)
	if err != nil || len(vecs) != 125 {
		t.Fatalf("gemini batch embed failed: count=%d err=%v", len(vecs), err)
	}
	if len(batchSizes) != 2 || batchSizes[0] != 100 || batchSizes[1] != 25 {
		t.Fatalf("expected sub-batches [100 25], got %v", batchSizes)
	}
	if batchModel != "models/gemini-embedding-001" || batchDims != 768 {
		t.Fatalf("batch item model=%q dims=%v, want models/gemini-embedding-001 / 768", batchModel, batchDims)
	}
	if vecs[0][0] < 0.599 || vecs[0][0] > 0.601 {
		t.Fatalf("batch vector not L2-normalized: %v", vecs[0])
	}
}

func TestCLIHeadlessInference_ArgModeAndSystemFlag(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-grok")
	script := "#!/bin/sh\nprintf '%s' \"$*\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	prov := domaininference.ProviderConfig{
		Kind:       domaininference.ProviderCLIHeadless,
		Command:    bin,
		Args:       []string{"-p"},
		ModelFlag:  "-m",
		SystemFlag: "--system-prompt",
		PromptMode: "arg",
	}
	inf := NewCLIHeadlessInference("grok-build", prov, "grok-4")
	out, err := inf.Complete(context.Background(), domaininference.CompletionRequest{System: "SYS", Prompt: "HELLO"})
	if err != nil {
		t.Fatalf("arg-mode cli failed: %v", err)
	}
	if !strings.Contains(out, "-m grok-4") || !strings.Contains(out, "--system-prompt SYS") || !strings.HasSuffix(out, "HELLO") {
		t.Fatalf("unexpected argv output: %q", out)
	}
}

func TestOpenAICompatEmbedder_AndProbeActiveProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"index":1,"embedding":[0.2,0.3]},{"index":0,"embedding":[0.0,0.1]}]}`))
	}))
	defer srv.Close()

	prov := domaininference.ProviderConfig{Kind: domaininference.ProviderOpenAICompat, BaseURL: srv.URL}
	emb := NewOpenAICompatEmbedder("mag", prov, "m-emb")
	vecs, err := emb.EmbedBatch(context.Background(), []string{"a", "b"})
	if err != nil || len(vecs) != 2 || vecs[0][0] != 0.0 || vecs[1][0] != 0.2 {
		t.Fatalf("unexpected batch embeddings: %v err=%v", vecs, err)
	}

	cfgPath := filepath.Join(t.TempDir(), "ai-providers.yaml")
	cfgYAML := "default_provider: grok-bot\nproviders:\n  grok-bot:\n    kind: xai_responses\n    base_url: https://api.x.ai\n    api_key_env: PROBE_XAI_KEY\n    default_model: grok-4\n"
	if err := os.WriteFile(cfgPath, []byte(cfgYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("UKAR_AI_PROVIDERS_PATH", cfgPath)
	t.Setenv("UKAR_AI_PROVIDER", "")
	t.Setenv("PROBE_XAI_KEY", "")
	if h := ProbeActiveProvider(context.Background()); h.Status != "warn" {
		t.Fatalf("expected warn without key, got %+v", h)
	}
	t.Setenv("PROBE_XAI_KEY", "xai-present")
	if h := ProbeActiveProvider(context.Background()); h.Status != "ok" || h.ProviderName != "grok-bot" {
		t.Fatalf("expected ok with key, got %+v", h)
	}

	// SelectCompleter must honor default_provider even with no OLLAMA_URL/MAGNITUDE_URL.
	t.Setenv("OLLAMA_URL", "")
	t.Setenv("MAGNITUDE_URL", "")
	got := SelectCompleter()
	if _, ok := got.(*XAIResponsesInference); !ok {
		t.Fatalf("SelectCompleter() = %T, want *XAIResponsesInference", got)
	}
}

