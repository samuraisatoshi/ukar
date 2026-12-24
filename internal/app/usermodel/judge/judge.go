// Package judge picks a winner among conflicting usermodel Observations for
// the same topic, using a local LLM (internal/domain/inference.LocalInference)
// instead of a hand-rolled heuristic — the same "offload low-complexity
// reasoning to a local model" idiom used elsewhere in UKAR.
package judge

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/usermodel"
)

// synthesisResult is the JSON shape requested from the model.
type synthesisResult struct {
	WinnerIndex int     `json:"winner_index"`
	Confidence  float64 `json:"confidence"`
}

// Synthesize asks llm to pick which of observations best represents the
// current truth for their shared topic and returns its index (into
// observations) plus the model's confidence in that pick. observations must
// be non-empty and share the same (WorkspaceID, Topic) partition — Synthesize
// itself does no partition/topic filtering, that is the caller's
// responsibility (see usermodel.UserModelService.Reconcile).
func Synthesize(ctx context.Context, llm inference.LocalInference, observations []usermodel.Observation) (winnerIndex int, confidence float64, err error) {
	if len(observations) == 0 {
		return 0, 0, fmt.Errorf("judge: Synthesize called with no observations")
	}
	if len(observations) == 1 {
		return 0, observations[0].Confidence, nil
	}

	req := inference.CompletionRequest{
		System: "You are reconciling conflicting facts learned about a user. " +
			"Given a numbered list of claims about the same topic, pick the ONE " +
			"claim that is most likely to still be true (prefer more recent, more " +
			"specific, and higher-confidence claims when they conflict). " +
			`Respond with ONLY a JSON object: {"winner_index": <int>, "confidence": <float 0..1>}. ` +
			"winner_index is the 0-based index of the winning claim in the list you were given.",
		Prompt: buildPrompt(observations),
	}

	raw, err := llm.Complete(ctx, req)
	if err != nil {
		return 0, 0, fmt.Errorf("judge: Complete: %w", err)
	}

	res, err := parseSynthesisResult(raw)
	if err != nil {
		return 0, 0, fmt.Errorf("judge: parse model output %q: %w", raw, err)
	}
	if res.WinnerIndex < 0 || res.WinnerIndex >= len(observations) {
		return 0, 0, fmt.Errorf("judge: model returned out-of-range winner_index %d for %d observations", res.WinnerIndex, len(observations))
	}
	return res.WinnerIndex, res.Confidence, nil
}

func buildPrompt(observations []usermodel.Observation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Topic: %s\n\nClaims:\n", observations[0].Topic)
	for i, o := range observations {
		fmt.Fprintf(&b, "%d. claim=%q evidence=%q confidence=%.2f type=%s created_at=%s\n",
			i, o.Claim, o.Evidence, o.Confidence, o.Type, o.CreatedAt.Format("2006-01-02T15:04:05Z07:00"))
	}
	return b.String()
}

// parseSynthesisResult extracts the JSON object from raw, tolerating a model
// that wraps it in prose or a markdown code fence.
func parseSynthesisResult(raw string) (synthesisResult, error) {
	var res synthesisResult
	trimmed := strings.TrimSpace(raw)

	if err := json.Unmarshal([]byte(trimmed), &res); err == nil {
		return res, nil
	}

	start := strings.IndexByte(trimmed, '{')
	end := strings.LastIndexByte(trimmed, '}')
	if start < 0 || end < start {
		return synthesisResult{}, fmt.Errorf("no JSON object found")
	}
	if err := json.Unmarshal([]byte(trimmed[start:end+1]), &res); err != nil {
		return synthesisResult{}, err
	}
	return res, nil
}
