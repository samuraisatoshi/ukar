package reflexion_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/reflexion"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
	"github.com/samuraisatoshi/ukar/internal/infra/reflexion"
)

const validThinkJSON = `{"analysis":"a","pros":["p"],"cons":["c"],"recommendation":"r","confidence_score":0.9}`
const validReviewJSON = `{"verdict":"ACCEPT","issues":[],"revised_confidence":0.9,"critique_summary":"ok"}`

// capturingServer records the last decoded Ollama /api/generate request body
// and replies with a fixed response, so tests can assert exactly what was
// sent (model, options.num_predict) without a live Ollama server.
type capturingServer struct {
	*httptest.Server
	lastBody map[string]any
}

func newCapturingServer(t *testing.T, response string) *capturingServer {
	t.Helper()
	cs := &capturingServer{}
	cs.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&cs.lastBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"response":` + jsonQuote(response) + `}`))
	}))
	return cs
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func newClientAgainst(t *testing.T, srv *httptest.Server) *ollama.Client {
	t.Helper()
	t.Setenv("OLLAMA_URL", srv.URL)
	return ollama.NewClient()
}

// newCloudClientAgainst configures a fake ollama.cloud credential file and
// points the cloud sibling at srv, so "-cloud" models (the reasoning default)
// route to the test server instead of erroring with "no credential file
// configured" or hitting the real Ollama Cloud endpoint.
func newCloudClientAgainst(t *testing.T, srv *httptest.Server) *ollama.Client {
	t.Helper()
	credFile := filepath.Join(t.TempDir(), "ollama.cloud")
	if err := os.WriteFile(credFile, []byte("API_KEY=test-key\n"), 0o600); err != nil {
		t.Fatalf("write fake cloud cred file: %v", err)
	}
	t.Setenv("UKAR_OLLAMA_CLOUD_FILE", credFile)
	t.Setenv("UKAR_OLLAMA_CLOUD_URL", srv.URL)
	return ollama.NewClient()
}

// TestProduce_SetsNumPredict_DefaultModel covers CD-REFLEXION-OLLAMA-RELIABILITY:
// an empty model must still send options.num_predict=5000 (the fix for the
// "unexpected end of JSON input" truncation bug) and resolve to the reasoning
// default (gpt-oss:20b-cloud) routed to the Ollama Cloud sibling.
func TestProduce_SetsNumPredict_DefaultModel(t *testing.T) {
	t.Setenv("OLLAMA_REASONING_MODEL", "gpt-oss:20b-cloud")
	srv := newCapturingServer(t, validThinkJSON)
	defer srv.Close()
	client := newCloudClientAgainst(t, srv.Server)

	p := reflexion.NewOllamaProducer(client)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := p.Produce(ctx, "question", nil, "")
	if err != nil {
		t.Fatalf("Produce: %v", err)
	}
	if result.Analysis != "a" {
		t.Fatalf("unexpected result: %+v", result)
	}

	options, ok := srv.lastBody["options"].(map[string]any)
	if !ok {
		t.Fatalf("request had no options field: %+v", srv.lastBody)
	}
	if numPredict, _ := options["num_predict"].(float64); numPredict != 5000 {
		t.Fatalf("num_predict = %v, want 5000", options["num_predict"])
	}
	if model, _ := srv.lastBody["model"].(string); model != "gpt-oss:20b" {
		t.Fatalf("model = %q, want gpt-oss:20b (cloud suffix stripped by ForModel before the request is sent)", model)
	}
}


// TestProduce_ExplicitModel_RoutesLocal covers the offline path: a caller-
// supplied model name (e.g. a local model chosen for speed) is sent verbatim,
// still with num_predict=5000.
func TestProduce_ExplicitModel_RoutesLocal(t *testing.T) {
	srv := newCapturingServer(t, validThinkJSON)
	defer srv.Close()
	client := newClientAgainst(t, srv.Server)

	p := reflexion.NewOllamaProducer(client)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := p.Produce(ctx, "question", nil, "llama3.2"); err != nil {
		t.Fatalf("Produce: %v", err)
	}

	if model, _ := srv.lastBody["model"].(string); model != "llama3.2" {
		t.Fatalf("model = %q, want llama3.2", model)
	}
	options, ok := srv.lastBody["options"].(map[string]any)
	if !ok {
		t.Fatalf("request had no options field: %+v", srv.lastBody)
	}
	if numPredict, _ := options["num_predict"].(float64); numPredict != 5000 {
		t.Fatalf("num_predict = %v, want 5000", options["num_predict"])
	}
}

// TestReview_SetsNumPredict mirrors the producer coverage for the reviewer path.
func TestReview_SetsNumPredict(t *testing.T) {
	t.Setenv("OLLAMA_REASONING_MODEL", "gpt-oss:20b-cloud")
	srv := newCapturingServer(t, validReviewJSON)
	defer srv.Close()
	client := newCloudClientAgainst(t, srv.Server)

	r := reflexion.NewOllamaReviewer(client)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	review, err := r.Review(ctx, &domain.ThinkResult{Analysis: "a"}, "")
	if err != nil {
		t.Fatalf("Review: %v", err)
	}
	if review.Verdict != domain.VerdictAccept {
		t.Fatalf("unexpected verdict: %+v", review)
	}

	options, ok := srv.lastBody["options"].(map[string]any)
	if !ok {
		t.Fatalf("request had no options field: %+v", srv.lastBody)
	}
	if numPredict, _ := options["num_predict"].(float64); numPredict != 5000 {
		t.Fatalf("num_predict = %v, want 5000", options["num_predict"])
	}
}

// TestProduce_TruncatedResponse_ErrorsInsteadOfPanicking documents the
// pre-existing (unchanged) defensive behavior of extractJSONBlock/parseThinkResult
// against a genuinely truncated model response — the failure mode reported in
// production before this fix. Confirms the fix targets the CAUSE (missing
// num_predict) without needing to also patch the parser.
func TestProduce_TruncatedResponse_ErrorsCleanly(t *testing.T) {
	srv := newCapturingServer(t, `{"analysis":"a truncated mid senten`)
	defer srv.Close()
	client := newClientAgainst(t, srv.Server)

	p := reflexion.NewOllamaProducer(client)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := p.Produce(ctx, "question", nil, ""); err == nil {
		t.Fatal("expected a parse error for truncated JSON, got nil")
	}
}

