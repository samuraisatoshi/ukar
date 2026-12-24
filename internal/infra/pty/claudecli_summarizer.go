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

// ClaudeCLIPTYSummarizer implements domainpty.PTYSummarizerPort via the claude
// CLI (headless), for hosts where Ollama is unavailable or undesirable
// (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY). It reuses the exact prompt and
// response-parsing logic OllamaPTYSummarizer already uses, so the two
// backends are interchangeable from the caller's perspective.
type ClaudeCLIPTYSummarizer struct {
	inf inference.LocalInference
}

// NewClaudeCLIPTYSummarizer returns a new summarizer backed by the claude CLI.
// Call claudecli.Available() first — this does not check again.
func NewClaudeCLIPTYSummarizer() *ClaudeCLIPTYSummarizer {
	return &ClaudeCLIPTYSummarizer{inf: claudecli.New()}
}

// Summarize mirrors OllamaPTYSummarizer.Summarize exactly, swapping only the
// backend that answers the prompt.
func (s *ClaudeCLIPTYSummarizer) Summarize(ctx context.Context, raw, sessionContext, expectedResult string) (*domainpty.PTYReadResult, error) {
	prompt := buildPTYSummarizePrompt(raw, sessionContext, expectedResult)
	resp, err := s.inf.Complete(ctx, inference.CompletionRequest{
		Prompt:      prompt,
		Temperature: ptrFloat64(summarizerTemperature),
	})
	if err != nil {
		return nil, fmt.Errorf("pty summarizer: claude-cli call failed: %w", err)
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

// NewPTYSummarizer selects the PTY summarizer backend: Ollama when OLLAMA_URL
// is set, else the claude CLI (headless) when available on PATH, else Ollama
// anyway — preserving the pre-existing behavior of always wiring an Ollama
// summarizer when neither signal is present (it simply errors at call time if
// no Ollama server is reachable) (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY).
func NewPTYSummarizer() domainpty.PTYSummarizerPort {
	if strings.TrimSpace(os.Getenv("OLLAMA_URL")) == "" && claudecli.Available() {
		return NewClaudeCLIPTYSummarizer()
	}
	return NewOllamaPTYSummarizer("")
}
