package reflexion

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/prompts"
	domain "github.com/samuraisatoshi/ukar/internal/domain/reflexion"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

const acceptConfidenceThreshold = 0.75

// OllamaReviewer implements domain.ReviewerPort via the shared ollama.Client
// (see OllamaProducer for why: Cloud/local routing, cooldown fallback,
// num_predict-aware Complete — CD-REFLEXION-OLLAMA-RELIABILITY).
type OllamaReviewer struct {
	client *ollama.Client
}

// NewOllamaReviewer creates an OllamaReviewer backed by client.
func NewOllamaReviewer(client *ollama.Client) *OllamaReviewer {
	return &OllamaReviewer{client: client}
}

// Review calls Ollama to critique result and returns a structured verdict.
// Retries (via ollama.Client's own cloud usage-limit/cooldown fallback) are
// handled inside Complete; no separate retry loop is needed here.
func (r *OllamaReviewer) Review(ctx context.Context, result *domain.ThinkResult, model string) (*domain.ReviewResult, error) {
	analysisJSON, _ := json.Marshal(result)
	rendered, err := prompts.DefaultRegistry.Render("reflexion/reviewer", map[string]any{
		"Analysis": string(analysisJSON),
	})
	if err != nil {
		return nil, fmt.Errorf("prompts: reflexion/reviewer: %w", err)
	}
	// reflexion/reviewer.prompt has no "---" delimiter (see OllamaProducer.Produce).
	prompt := rendered.User
	if rendered.System != "" {
		prompt = rendered.System + "\n\n" + rendered.User
	}

	raw, err := resolveInference(r.client, model).Complete(ctx, inference.CompletionRequest{
		Prompt:    prompt,
		MaxTokens: reflexionMaxTokens,
	})
	if err != nil {
		return nil, fmt.Errorf("ollama reviewer call failed: %w", err)
	}

	review, parseErr := parseReviewResult(raw)
	if parseErr != nil {
		return nil, fmt.Errorf("reviewer response parse failed: %w\nraw excerpt: %.200s", parseErr, raw)
	}
	return review, nil
}

// ── internal ─────────────────────────────────────────────────────────────────

func parseReviewResult(raw string) (*domain.ReviewResult, error) {
	jsonStr := extractJSONBlock(raw)
	var result domain.ReviewResult
	if err := json.Unmarshal([]byte(jsonStr), &result); err != nil {
		return nil, err
	}
	switch result.Verdict {
	case domain.VerdictAccept, domain.VerdictReject, domain.VerdictRevise:
		// valid
	default:
		// Normalise common variations before failing
		upper := strings.ToUpper(string(result.Verdict))
		switch upper {
		case "ACCEPT":
			result.Verdict = domain.VerdictAccept
		case "REJECT":
			result.Verdict = domain.VerdictReject
		case "REVISE":
			result.Verdict = domain.VerdictRevise
		default:
			return nil, fmt.Errorf("invalid verdict %q — must be ACCEPT, REJECT, or REVISE", result.Verdict)
		}
	}
	return &result, nil
}
