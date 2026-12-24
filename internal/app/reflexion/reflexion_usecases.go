package reflexion

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/reflexion"
)

const (
	defaultMaxCycles = 3
	maxCyclesLimit   = 5
)

// ThinkUseCases orchestrates producer-reviewer cycles for structured reasoning.
type ThinkUseCases struct {
	producer domain.ProducerPort
	reviewer domain.ReviewerPort
}

// NewThinkUseCases constructs the use case with injected ports.
func NewThinkUseCases(producer domain.ProducerPort, reviewer domain.ReviewerPort) *ThinkUseCases {
	return &ThinkUseCases{producer: producer, reviewer: reviewer}
}

// Execute runs the producer-reviewer cycle for the given input and returns the
// final session result. Cycle flow:
//  1. Producer generates ThinkResult
//  2. Reviewer evaluates → ACCEPT (done) | REVISE (next cycle with critique) | REJECT (stop)
//  3. Repeat until ACCEPT, REJECT, or max_cycles reached
func (uc *ThinkUseCases) Execute(ctx context.Context, input *domain.ThinkInput) (*domain.ThinkSession, error) {
	if err := validateInput(input); err != nil {
		return nil, err
	}

	maxCycles := input.MaxCycles
	if maxCycles <= 0 {
		maxCycles = defaultMaxCycles
	}

	enrichment := input.Context
	var lastResult *domain.ThinkResult
	var lastVerdict domain.ReviewVerdict
	cyclesRun := 0

	for cycle := 1; cycle <= maxCycles; cycle++ {
		cyclesRun = cycle
		slog.Info("think: producer cycle", "cycle", cycle, "model", input.Model)

		result, err := uc.producer.Produce(ctx, input.Question, enrichment, input.Model)
		if err != nil {
			return nil, fmt.Errorf("producer cycle %d failed: %w", cycle, err)
		}
		lastResult = result

		review, err := uc.reviewer.Review(ctx, result, input.Model)
		if err != nil {
			return nil, fmt.Errorf("reviewer cycle %d failed: %w", cycle, err)
		}
		lastVerdict = review.Verdict

		slog.Info("think: reviewer verdict",
			"cycle", cycle,
			"verdict", review.Verdict,
			"revised_confidence", review.RevisedConfidence,
		)

		switch review.Verdict {
		case domain.VerdictAccept:
			// Done — return current result with reviewer's confidence
			return buildSession(lastResult, review, cyclesRun), nil

		case domain.VerdictReject:
			return buildSession(lastResult, review, cyclesRun), nil

		case domain.VerdictRevise:
			// Enrich next cycle with critique context
			if enrichment == nil {
				enrichment = make(map[string]string)
			}
			enrichment["previous_critique"] = review.CritiqueSummary
			enrichment["previous_issues"] = strings.Join(review.Issues, "; ")
		}
	}

	// max_cycles exhausted — return best effort
	var finalReview *domain.ReviewResult
	if lastResult != nil {
		// Best-effort final review (ignore error — we return what we have)
		if r, err := uc.reviewer.Review(ctx, lastResult, input.Model); err == nil {
			finalReview = r
			lastVerdict = r.Verdict
		}
	}
	if finalReview == nil {
		finalReview = &domain.ReviewResult{
			Verdict:           domain.VerdictRevise,
			RevisedConfidence: lastResult.ConfidenceScore,
			CritiqueSummary:   "max cycles reached without ACCEPT",
		}
		lastVerdict = domain.VerdictRevise
	}
	_ = lastVerdict
	return buildSession(lastResult, finalReview, cyclesRun), nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func validateInput(input *domain.ThinkInput) error {
	if input == nil {
		return fmt.Errorf("input is required")
	}
	if strings.TrimSpace(input.Question) == "" {
		return fmt.Errorf("question is required")
	}
	if input.MaxCycles < 0 || input.MaxCycles > maxCyclesLimit {
		return fmt.Errorf("max_cycles must be between 0 and %d", maxCyclesLimit)
	}
	return nil
}

func buildSession(result *domain.ThinkResult, review *domain.ReviewResult, cyclesRun int) *domain.ThinkSession {
	confidence := result.ConfidenceScore
	if review.RevisedConfidence > 0 {
		confidence = review.RevisedConfidence
	}
	return &domain.ThinkSession{
		Analysis:        result.Analysis,
		Pros:            result.Pros,
		Cons:            result.Cons,
		Recommendation:  result.Recommendation,
		ConfidenceScore: confidence,
		CyclesRun:       cyclesRun,
		FinalVerdict:    review.Verdict,
	}
}
