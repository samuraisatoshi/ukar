package pty

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
	"github.com/samuraisatoshi/ukar/internal/infra/claudecli"
)

// ClaudeCLIPTYSummarizer implements domainpty.PTYSummarizerPort via any configured
// inference.LocalInference backend (originally claude CLI headless) for hosts
// where local Ollama is unavailable or undesirable.
type ClaudeCLIPTYSummarizer struct {
	inf inference.LocalInference
}

// NewClaudeCLIPTYSummarizer returns a new summarizer backed by the claude CLI.
func NewClaudeCLIPTYSummarizer() *ClaudeCLIPTYSummarizer {
	return &ClaudeCLIPTYSummarizer{inf: claudecli.New()}
}

// NewInferencePTYSummarizer returns a summarizer backed by any LocalInference provider.
func NewInferencePTYSummarizer(inf inference.LocalInference) *ClaudeCLIPTYSummarizer {
	return &ClaudeCLIPTYSummarizer{inf: inf}
}

// Summarize mirrors OllamaPTYSummarizer.Summarize using s.inf.
func (s *ClaudeCLIPTYSummarizer) Summarize(ctx context.Context, raw, sessionContext, expectedResult string) (*domainpty.PTYReadResult, error) {
	prompt := buildPTYSummarizePrompt(raw, sessionContext, expectedResult)
	resp, err := s.inf.Complete(ctx, inference.CompletionRequest{
		Prompt:      prompt,
		Temperature: ptrFloat64(summarizerTemperature),
	})
	if err != nil {
		return nil, fmt.Errorf("pty summarizer: inference call failed: %w", err)
	}

	summary, verdict, parseErr := parseSummarizeResponse(resp)
	if parseErr != nil {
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

func ptrFloat64(v float64) *float64 { return &v }

// NewPTYSummarizer selects the PTY summarizer backend when callers do not inject
// a declarative provider via NewInferencePTYSummarizer: Ollama when OLLAMA_URL
// is set, else claude-cli headless when on PATH, else Ollama.
func NewPTYSummarizer() domainpty.PTYSummarizerPort {
	if strings.TrimSpace(os.Getenv("OLLAMA_URL")) == "" && claudecli.Available() {
		return NewClaudeCLIPTYSummarizer()
	}
	return NewOllamaPTYSummarizer("")
}
