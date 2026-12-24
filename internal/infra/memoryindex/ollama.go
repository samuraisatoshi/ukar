package memoryindex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

// EmbedBatch is the number of texts in one request.
const EmbedBatch = 32

// DefaultEmbedTimeout is the time that one embedding request may take. The route budget of the memory tools is tied to it.
const DefaultEmbedTimeout = 45 * time.Second

// OllamaEmbedder asks a local Ollama server for embeddings. It sends no text anywhere else.
type OllamaEmbedder struct {
	URL    string
	Model  string
	Client *http.Client
}

// Embed gives one vector for each text, in the same order. A wrong count of vectors is an error.
func (o OllamaEmbedder) Embed(ctx context.Context, texts []string) ([][]float64, error) {
	if !isLocalURL(o.URL) {
		return nil, fmt.Errorf("%w: %q: no text is sent", ds.ErrNotLocal, o.URL)
	}
	client := o.Client
	if client == nil {
		// A redirect could send the text to another host, so the default client follows none.
		client = &http.Client{Timeout: DefaultEmbedTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	out := make([][]float64, 0, len(texts))
	for i := 0; i < len(texts); i += EmbedBatch {
		batch := texts[i:min(i+EmbedBatch, len(texts))]
		body, err := json.Marshal(map[string]any{"model": o.Model, "input": batch})
		if err != nil {
			return nil, fmt.Errorf("memoryindex: build the embedding request: %w", err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(o.URL, "/")+"/api/embed", bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("memoryindex: build the embedding request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("memoryindex: call %s: %w", o.URL, err)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("memoryindex: read the embedding answer: %w", err)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("memoryindex: the embedding server answered %d: %s", resp.StatusCode, snippet(raw))
		}
		var ans struct {
			Embeddings [][]float64 `json:"embeddings"`
		}
		if err := json.Unmarshal(raw, &ans); err != nil {
			return nil, fmt.Errorf("memoryindex: the embedding answer is not valid JSON: %w", err)
		}
		if len(ans.Embeddings) != len(batch) {
			return nil, fmt.Errorf("memoryindex: asked for %d embeddings and got %d", len(batch), len(ans.Embeddings))
		}
		out = append(out, ans.Embeddings...)
	}
	return out, nil
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}

// isLocalURL reports that a URL points to this machine: the host is localhost or a loopback address.
func isLocalURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return false
	}
	if u.Hostname() == "localhost" {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsLoopback()
}
