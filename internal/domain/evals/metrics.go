package evals

import (
	"fmt"
	"strings"
)

// GoldenCase defines one deterministic retrieval, ontology, and tool-selection test case.
type GoldenCase struct {
	ID              string   `json:"id"`
	Query           string   `json:"query"`
	ExpectedIDs     []string `json:"expected_ids"`
	ExpectedRuleIDs []string `json:"expected_rule_ids"`
	ExpectedTool    string   `json:"expected_tool"`
	MaxTokens       int      `json:"max_tokens"`
}

// CaseResult stores computed metrics for one GoldenCase.
type CaseResult struct {
	ID              string  `json:"id"`
	RecallAt5       float64 `json:"recall_at_5"`
	MRR             float64 `json:"mrr"`
	GroundingRate   float64 `json:"grounding_rate"`
	TokenEfficiency float64 `json:"token_efficiency"`
	ToolAccurate    bool    `json:"tool_accurate"`
	TokensUsed      int     `json:"tokens_used"`
}

// EvalThresholds defines minimum passing averages for the evaluation gate.
type EvalThresholds struct {
	MinRecallAt5       float64 `json:"min_recall_at_5"`
	MinMRR             float64 `json:"min_mrr"`
	MinGroundingRate   float64 `json:"min_grounding_rate"`
	MinTokenEfficiency float64 `json:"min_token_efficiency"`
	MinToolAccuracy    float64 `json:"min_tool_accuracy"`
}

// DefaultThresholds returns baseline quality gate thresholds.
func DefaultThresholds() EvalThresholds {
	return EvalThresholds{
		MinRecallAt5:       0.75,
		MinMRR:             0.60,
		MinGroundingRate:   0.80,
		MinTokenEfficiency: 0.70,
		MinToolAccuracy:    0.85,
	}
}

// EvalReport aggregates all CaseResults and gate pass/fail status.
type EvalReport struct {
	Passed             bool         `json:"passed"`
	CaseCount          int          `json:"case_count"`
	AvgRecallAt5       float64      `json:"avg_recall_at_5"`
	AvgMRR             float64      `json:"avg_mrr"`
	AvgGroundingRate   float64      `json:"avg_grounding_rate"`
	AvgTokenEfficiency float64      `json:"avg_token_efficiency"`
	ToolAccuracy       float64      `json:"tool_accuracy"`
	Cases              []CaseResult `json:"cases"`
	Failures           []string     `json:"failures,omitempty"`
}

// RecallAtK computes |retrieved[:k] ∩ expected| / |expected| in [0, 1].
func RecallAtK(retrieved, expected []string, k int) float64 {
	if len(expected) == 0 {
		return 1.0
	}
	if k <= 0 || len(retrieved) == 0 {
		return 0.0
	}
	limit := k
	if limit > len(retrieved) {
		limit = len(retrieved)
	}
	expSet := make(map[string]struct{}, len(expected))
	for _, id := range expected {
		if t := strings.TrimSpace(id); t != "" {
			expSet[t] = struct{}{}
		}
	}
	if len(expSet) == 0 {
		return 1.0
	}
	hits := 0
	seen := make(map[string]struct{}, limit)
	for _, id := range retrieved[:limit] {
		t := strings.TrimSpace(id)
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		if _, ok := expSet[t]; ok {
			hits++
		}
	}
	return float64(hits) / float64(len(expSet))
}

// ReciprocalRank returns 1/(rank+1) of the first expected item found in retrieved, or 0.
func ReciprocalRank(retrieved, expected []string) float64 {
	if len(expected) == 0 {
		return 1.0
	}
	expSet := make(map[string]struct{}, len(expected))
	for _, id := range expected {
		if t := strings.TrimSpace(id); t != "" {
			expSet[t] = struct{}{}
		}
	}
	for i, id := range retrieved {
		if _, ok := expSet[strings.TrimSpace(id)]; ok {
			return 1.0 / float64(i+1)
		}
	}
	return 0.0
}

// OntologyGroundingRate returns the fraction of expected rule IDs present in returnedIDs.
func OntologyGroundingRate(returnedIDs, expectedRules []string) float64 {
	return RecallAtK(returnedIDs, expectedRules, len(returnedIDs))
}

// TokenEfficiency scores how well used stays within budget:
// returns 0 when budget <= 0 or used > budget; returns 1 when used == 0;
// otherwise returns 1 - (used / (2 * budget)) clamped to [0.5, 1.0] for valid fits.
func TokenEfficiency(used, budget int) float64 {
	if budget <= 0 || used < 0 || used > budget {
		return 0.0
	}
	if used == 0 {
		return 1.0
	}
	return 1.0 - (float64(used) / float64(2*budget))
}

// EvaluateReport computes averages and checks every threshold strictly.
func EvaluateReport(results []CaseResult, th EvalThresholds) EvalReport {
	rep := EvalReport{
		CaseCount: len(results),
		Cases:     results,
	}
	if len(results) == 0 {
		rep.Failures = append(rep.Failures, "no evaluation cases executed")
		return rep
	}
	var sumR, sumM, sumG, sumT float64
	var toolHits int
	for _, r := range results {
		sumR += r.RecallAt5
		sumM += r.MRR
		sumG += r.GroundingRate
		sumT += r.TokenEfficiency
		if r.ToolAccurate {
			toolHits++
		}
	}
	n := float64(len(results))
	rep.AvgRecallAt5 = sumR / n
	rep.AvgMRR = sumM / n
	rep.AvgGroundingRate = sumG / n
	rep.AvgTokenEfficiency = sumT / n
	rep.ToolAccuracy = float64(toolHits) / n

	if rep.AvgRecallAt5 < th.MinRecallAt5 {
		rep.Failures = append(rep.Failures, fmt.Sprintf("recall@5 %.3f < %.3f", rep.AvgRecallAt5, th.MinRecallAt5))
	}
	if rep.AvgMRR < th.MinMRR {
		rep.Failures = append(rep.Failures, fmt.Sprintf("mrr %.3f < %.3f", rep.AvgMRR, th.MinMRR))
	}
	if rep.AvgGroundingRate < th.MinGroundingRate {
		rep.Failures = append(rep.Failures, fmt.Sprintf("grounding %.3f < %.3f", rep.AvgGroundingRate, th.MinGroundingRate))
	}
	if rep.AvgTokenEfficiency < th.MinTokenEfficiency {
		rep.Failures = append(rep.Failures, fmt.Sprintf("token_efficiency %.3f < %.3f", rep.AvgTokenEfficiency, th.MinTokenEfficiency))
	}
	if rep.ToolAccuracy < th.MinToolAccuracy {
		rep.Failures = append(rep.Failures, fmt.Sprintf("tool_accuracy %.3f < %.3f", rep.ToolAccuracy, th.MinToolAccuracy))
	}
	rep.Passed = len(rep.Failures) == 0
	return rep
}
