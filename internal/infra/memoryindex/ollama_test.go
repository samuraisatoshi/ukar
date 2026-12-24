package memoryindex

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

// fakeOllama answers /api/embed with one vector [len(text), 1] for each input text.
func fakeOllama(t *testing.T, requests *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embed" || r.Method != http.MethodPost {
			http.Error(w, "wrong route", http.StatusNotFound)
			return
		}
		requests.Add(1)
		var in struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Model != "m1" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		vecs := make([][]float64, len(in.Input))
		for i, s := range in.Input {
			vecs[i] = []float64{float64(len(s)), 1}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": vecs})
	}))
}

func TestEmbedGivesOneVectorForEachTextInOrder(t *testing.T) {
	var n atomic.Int32
	srv := fakeOllama(t, &n)
	defer srv.Close()
	vecs, err := OllamaEmbedder{URL: srv.URL + "/", Model: "m1"}.Embed(context.Background(), []string{"a", "bb", "ccc"})
	if err != nil || len(vecs) != 3 || vecs[0][0] != 1 || vecs[2][0] != 3 || n.Load() != 1 {
		t.Fatalf("vectors = %v, error = %v, requests %d: want 3 in order from 1 request", vecs, err, n.Load())
	}
}

func TestEmbedSendsBatchesOf32(t *testing.T) {
	var n atomic.Int32
	srv := fakeOllama(t, &n)
	defer srv.Close()
	texts := make([]string, 70)
	for i := range texts {
		texts[i] = strings.Repeat("x", i+1)
	}
	vecs, err := OllamaEmbedder{URL: srv.URL, Model: "m1"}.Embed(context.Background(), texts)
	if err != nil || len(vecs) != 70 || n.Load() != 3 || vecs[69][0] != 70 || EmbedBatch != 32 {
		t.Fatalf("vectors %d, error = %v, requests %d: want 70 vectors from 3 requests (32, 32, 6)", len(vecs), err, n.Load())
	}
}

func TestEmbedNoTextMakesNoRequest(t *testing.T) {
	var n atomic.Int32
	srv := fakeOllama(t, &n)
	defer srv.Close()
	vecs, err := OllamaEmbedder{URL: srv.URL, Model: "m1"}.Embed(context.Background(), nil)
	if err != nil || len(vecs) != 0 || n.Load() != 0 {
		t.Fatalf("vectors = %v, error = %v, requests %d", vecs, err, n.Load())
	}
}

func TestEmbedServerErrorIsAnErrorWithTheStatusAndTheBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "model not found", http.StatusNotFound)
	}))
	defer srv.Close()
	_, err := OllamaEmbedder{URL: srv.URL, Model: "m1"}.Embed(context.Background(), []string{"a"})
	if err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "model not found") {
		t.Fatalf("error = %v, want the status and the body", err)
	}
}

func TestEmbedWrongCountIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"embeddings":[[1,2]]}`))
	}))
	defer srv.Close()
	_, err := OllamaEmbedder{URL: srv.URL, Model: "m1"}.Embed(context.Background(), []string{"a", "b"})
	if err == nil || !strings.Contains(err.Error(), "asked for 2 embeddings and got 1") {
		t.Fatalf("error = %v", err)
	}
}

func TestEmbedBadJSONIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not json"))
	}))
	defer srv.Close()
	if _, err := (OllamaEmbedder{URL: srv.URL, Model: "m1"}).Embed(context.Background(), []string{"a"}); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Fatalf("error = %v", err)
	}
}

func TestEmbedServerDownAndCancelledContextAreErrors(t *testing.T) {
	srv := fakeOllama(t, new(atomic.Int32))
	url := srv.URL
	srv.Close()
	if _, err := (OllamaEmbedder{URL: url, Model: "m1"}).Embed(context.Background(), []string{"a"}); err == nil || !strings.Contains(err.Error(), "call "+url) {
		t.Fatalf("server down: error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	live := fakeOllama(t, new(atomic.Int32))
	defer live.Close()
	if _, err := (OllamaEmbedder{URL: live.URL, Model: "m1"}).Embed(ctx, []string{"a"}); err == nil {
		t.Fatal("a cancelled context must be an error")
	}
}

func TestEmbedBadURLIsRefusedAsNotLocal(t *testing.T) {
	_, err := OllamaEmbedder{URL: "://bad", Model: "m1"}.Embed(context.Background(), []string{"a"})
	if !errors.Is(err, ds.ErrNotLocal) {
		t.Fatalf("error = %v, want ErrNotLocal for a URL that cannot be parsed", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestEmbedRefusesANonLocalServerAndSendsNothing(t *testing.T) {
	var sent atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		sent.Add(1)
		return nil, errors.New("the embedder must not send a request")
	})}
	for _, u := range []string{"https://example.com", "http://10.0.0.5:11434", "http://192.168.1.2", "http://ollama.internal:11434", ""} {
		_, err := OllamaEmbedder{URL: u, Model: "m1", Client: client}.Embed(context.Background(), []string{"secret memory text"})
		if !errors.Is(err, ds.ErrNotLocal) || strings.Contains(err.Error(), "secret memory text") {
			t.Errorf("URL %q: error = %v, want ErrNotLocal without the text", u, err)
		}
	}
	if sent.Load() != 0 {
		t.Fatalf("%d requests left the embedder, want 0", sent.Load())
	}
}

func TestIsLocalURL(t *testing.T) {
	for u, want := range map[string]bool{
		"http://localhost:11434":    true,
		"http://127.0.0.1:11434":    true,
		"http://127.1.2.3":          true,
		"http://[::1]:11434":        true,
		"https://example.com":       false,
		"http://10.0.0.5:11434":     false,
		"http://localhost.evil.com": false,
		"http://127.0.0.1.evil.com": false,
		"://bad":                    false,
		"":                          false,
	} {
		if got := isLocalURL(u); got != want {
			t.Errorf("isLocalURL(%q) = %v, want %v", u, got, want)
		}
	}
}

func TestEmbedDoesNotFollowARedirectToAnotherHost(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/api/embed", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	_, err := OllamaEmbedder{URL: srv.URL, Model: "m1"}.Embed(context.Background(), []string{"a"})
	if err == nil || !strings.Contains(err.Error(), "307") || hits.Load() != 0 {
		t.Fatalf("error = %v, redirected hits %d: want a 307 error and no request to the other host", err, hits.Load())
	}
}

func TestSnippetCutsALongBody(t *testing.T) {
	if got := snippet([]byte(strings.Repeat("x", 300))); len(got) != 203 || !strings.HasSuffix(got, "...") {
		t.Fatalf("snippet has %d characters, want 200 and an ellipsis", len(got))
	}
}
