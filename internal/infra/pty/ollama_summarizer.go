package pty

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
)

const (
	summarizerOllamaURL   = "http://localhost:11434/api/generate"
	summarizerTemperature = 0.1
	summarizerTimeout     = 60 * time.Second
)

// OllamaPTYSummarizer implements domainpty.PTYSummarizerPort using a local Ollama instance.
type OllamaPTYSummarizer struct {
	ollamaURL  string
	model      string
	httpClient *http.Client
}

// NewOllamaPTYSummarizer returns a new summarizer; pass empty ollamaURL to use the default.
// Model is read from $OLLAMA_SUMMARY_MODEL or WithModel; empty fails closed.
func NewOllamaPTYSummarizer(ollamaURL string) *OllamaPTYSummarizer {
	if ollamaURL == "" {
		ollamaURL = summarizerOllamaURL
	}
	return &OllamaPTYSummarizer{
		ollamaURL:  ollamaURL,
		model:      strings.TrimSpace(os.Getenv("OLLAMA_SUMMARY_MODEL")),
		httpClient: &http.Client{Timeout: summarizerTimeout},
	}
}

// WithModel configures the explicit model name used by Summarize.
func (s *OllamaPTYSummarizer) WithModel(model string) *OllamaPTYSummarizer {
	s.model = strings.TrimSpace(model)
	return s
}

// Summarize calls Ollama to interpret raw PTY output in light of the session context.
// Returns PTYReadResult{Raw, Summary, Verdict} where Verdict ∈ {ok, warn, error}.
func (s *OllamaPTYSummarizer) Summarize(ctx context.Context, raw, sessionContext, expectedResult string) (*domainpty.PTYReadResult, error) {
	if s.model == "" {
		return nil, errors.New("pty summarizer: model is not configured (set roles.summary.model in config/ai-providers.yaml or OLLAMA_SUMMARY_MODEL)")
	}
	prompt := buildPTYSummarizePrompt(raw, sessionContext, expectedResult)
	resp, err := s.callOllama(ctx, s.model, prompt)
	if err != nil {
		return nil, fmt.Errorf("pty summarizer: ollama call failed: %w", err)
	}

	summary, verdict, parseErr := parseSummarizeResponse(resp)
	if parseErr != nil {
		// Graceful degradation: return raw + the unparsed text as summary with warn verdict.
		return &domainpty.PTYReadResult{
			Raw:     raw,
			Summary: strings.TrimSpace(resp),
			Verdict: "warn",
		}, nil
	}

	return &domainpty.PTYReadResult{
		Raw:     raw,
		Summary: summary,
		Verdict: verdict,
	}, nil
}

// ── internal ──────────────────────────────────────────────────────────────────

type ptySummarizerOllamaReq struct {
	Model   string         `json:"model"`
	Prompt  string         `json:"prompt"`
	Stream  bool           `json:"stream"`
	Options map[string]any `json:"options"`
}

type ptySummarizerOllamaResp struct {
	Response string `json:"response"`
}

type ptySummarizeResult struct {
	Summary string `json:"summary"`
	Verdict string `json:"verdict"`
}

func (s *OllamaPTYSummarizer) callOllama(ctx context.Context, model, prompt string) (string, error) {
	body, err := json.Marshal(ptySummarizerOllamaReq{
		Model:  model,
		Prompt: prompt,
		Stream: false,
		Options: map[string]any{
			"temperature": summarizerTemperature,
		},
	})
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.ollamaURL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ollama returned HTTP %d", resp.StatusCode)
	}

	var out ptySummarizerOllamaResp
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("decode ollama response: %w", err)
	}
	return out.Response, nil
}

func buildPTYSummarizePrompt(raw, sessionContext, expectedResult string) string {
	var sb strings.Builder
	sb.WriteString("You are a shell output interpreter. Analyze the terminal output and respond ONLY with valid JSON:\n")
	sb.WriteString("{\"summary\": \"1-3 sentence summary of what happened\", \"verdict\": \"ok|warn|error\"}\n\n")
	sb.WriteString("Verdict rules:\n")
	sb.WriteString("  ok    — output matches expected result, no errors\n")
	sb.WriteString("  warn  — partial success, unexpected output, or ambiguous result\n")
	sb.WriteString("  error — clear error, exception, non-zero exit, or missing expected result\n\n")
	if sessionContext != "" {
		sb.WriteString("Session context: ")
		sb.WriteString(sessionContext)
		sb.WriteString("\n")
	}
	if expectedResult != "" {
		sb.WriteString("Expected result: ")
		sb.WriteString(expectedResult)
		sb.WriteString("\n")
	}
	sb.WriteString("\nTerminal output:\n```\n")
	// Truncate raw output to avoid huge prompts (keep last 4 KiB)
	if len(raw) > 4096 {
		raw = "...(truncated)...\n" + raw[len(raw)-4096:]
	}
	sb.WriteString(raw)
	sb.WriteString("\n```\n\nRespond ONLY with the JSON object. No markdown, no explanation outside the JSON.")
	return sb.String()
}

func parseSummarizeResponse(raw string) (summary, verdict string, err error) {
	text := strings.TrimSpace(raw)
	// Strip markdown fences if present
	if idx := strings.Index(text, "```json"); idx != -1 {
		start := idx + len("```json")
		if end := strings.Index(text[start:], "```"); end != -1 {
			text = strings.TrimSpace(text[start : start+end])
		}
	} else if idx := strings.Index(text, "```"); idx != -1 {
		start := idx + 3
		if end := strings.Index(text[start:], "```"); end != -1 {
			text = strings.TrimSpace(text[start : start+end])
		}
	}
	// Find last complete JSON object
	lastClose := strings.LastIndex(text, "}")
	if lastClose == -1 {
		return "", "", fmt.Errorf("no JSON object in response")
	}
	depth := 0
	start := 0
	for i := lastClose; i >= 0; i-- {
		switch text[i] {
		case '}':
			depth++
		case '{':
			depth--
		}
		if depth == 0 {
			start = i
			break
		}
	}

	var result ptySummarizeResult
	if jsonErr := json.Unmarshal([]byte(text[start:lastClose+1]), &result); jsonErr != nil {
		return "", "", jsonErr
	}
	if result.Summary == "" {
		return "", "", fmt.Errorf("missing summary field")
	}
	switch result.Verdict {
	case "ok", "warn", "error":
	default:
		result.Verdict = "warn"
	}
	return result.Summary, result.Verdict, nil
}
