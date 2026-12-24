//go:build modelexp

// EP-SUMMARIZATION W2 (CD-SUMMARIZER-ACVC-MODELSEL) — experimental harness, NOT
// shipped (build tag modelexp). Runs the REAL SummarizeLog pipeline unchanged,
// swapping only the LogCompleter model, over fixture logs, and records
// summary+latency per (model×fixture) to a JSON file for ACVC scoring.
//
// Run:
//   MODELS="llama3.2:latest,gpt-oss:20b,gpt-oss:20b-cloud,gemma4:31b-cloud" \
//   FX="<fixtures dir>" OUT="<results.json>" \
//   go test -tags modelexp -mod=mod -run TestModelExperiment \
//     ./internal/app/runbook/ -v -timeout 60m
package runbookapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type ollamaCompleter struct {
	model string
	url   string
	hc    *http.Client
}

func (o ollamaCompleter) Complete(ctx context.Context, prompt string) (string, error) {
	reqBody, _ := json.Marshal(map[string]any{
		"model":   o.model,
		"prompt":  prompt,
		"stream":  false,
		"options": map[string]any{"temperature": 0.1},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.url+"/api/generate", bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := o.hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ollama %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Response string `json:"response"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	return out.Response, nil
}

type expResult struct {
	Model     string  `json:"model"`
	Fixture   string  `json:"fixture"`
	Desc      string  `json:"desc"`
	Summary   string  `json:"summary"`
	Err       string  `json:"err,omitempty"`
	LatencyS float64 `json:"latency_s"`
}

func TestModelExperiment(t *testing.T) {
	models := strings.Split(os.Getenv("MODELS"), ",")
	fxDir := os.Getenv("FX")
	outPath := os.Getenv("OUT")
	if len(models) == 0 || models[0] == "" || fxDir == "" || outPath == "" {
		t.Fatal("set MODELS, FX, OUT env vars")
	}
	url := os.Getenv("OLLAMA_URL")
	if url == "" {
		url = "http://localhost:11434"
	}
	fixtures := []struct{ name, file, desc string }{
		{"f1_success", "f1_success.txt", "npm test (vitest)"},
		{"f2_failure", "f2_failure.txt", "go build ./..."},
		{"f3_multichunk", "f3_multichunk.txt", "go test -v ./internal/..."},
	}
	opts := DefaultSummarizeOpts()
	hc := &http.Client{Timeout: 150 * time.Second}

	var results []expResult
	for _, m := range models {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		comp := ollamaCompleter{model: m, url: url, hc: hc}
		for _, fx := range fixtures {
			path := filepath.Join(fxDir, fx.file)
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
			start := time.Now()
			sum, err := SummarizeLog(ctx, comp, path, fx.desc, opts)
			elapsed := time.Since(start).Seconds()
			cancel()
			r := expResult{Model: m, Fixture: fx.name, Desc: fx.desc, Summary: sum, LatencyS: elapsed}
			if err != nil {
				r.Err = err.Error()
			}
			results = append(results, r)
			t.Logf("%s / %s -> %.1fs err=%v", m, fx.name, elapsed, err)
		}
	}
	buf, _ := json.MarshalIndent(results, "", "  ")
	if err := os.WriteFile(outPath, buf, 0o644); err != nil {
		t.Fatalf("write results: %v", err)
	}
	t.Logf("wrote %d results to %s", len(results), outPath)
}
