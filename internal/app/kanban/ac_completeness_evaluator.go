package kbapp

import (
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// AcCompletenessEvaluator evaluates whether a card's acceptance criteria meet
// the quality bar required before grooming is considered complete.
// Detection is purely local (no LLM call) for determinism and low latency.
type AcCompletenessEvaluator struct{}

// NewAcCompletenessEvaluator returns a ready-to-use evaluator.
func NewAcCompletenessEvaluator() *AcCompletenessEvaluator {
	return &AcCompletenessEvaluator{}
}

// Evaluate scores the card's criteria against the profile.
// Score = non-vague count / MinRequired, capped at 1.0.
// Passed = Score >= 0.6 AND len(criteria) >= MinRequired.
func (e *AcCompletenessEvaluator) Evaluate(card kanban.Card, profile kanban.ComplexityProfile) kanban.AcCompletenessResult {
	minRequired := kanban.MinRequiredACs(profile)
	var issues []string
	nonVague := 0

	for i, c := range card.Criteria {
		if vague, pattern := isVague(c.Description); vague {
			issues = append(issues, fmt.Sprintf("AC[%d] is vague (matches pattern %q): %q", i, pattern, c.Description))
		} else {
			nonVague++
		}
	}

	if len(card.Criteria) < minRequired {
		issues = append(issues, fmt.Sprintf("insufficient criteria: have %d, need %d", len(card.Criteria), minRequired))
	}

	score := float32(nonVague) / float32(minRequired)
	if score > 1.0 {
		score = 1.0
	}
	passed := score >= 0.6 && len(card.Criteria) >= minRequired

	return kanban.AcCompletenessResult{
		Score:       score,
		Issues:      issues,
		MinRequired: minRequired,
		Passed:      passed,
	}
}

// isVague returns true when the description contains a vague pattern substring.
func isVague(description string) (bool, string) {
	lower := strings.ToLower(description)
	for _, p := range kanban.VaguePatterns() {
		if strings.Contains(lower, p) {
			return true, p
		}
	}
	return false, ""
}
