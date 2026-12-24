package evals

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	domevals "github.com/samuraisatoshi/ukar/internal/domain/evals"
)

// EvalBackend abstracts retrieval, context packing, and tool routing for evaluation.
type EvalBackend interface {
	SearchIDs(ctx context.Context, query string) ([]string, error)
	ContextPack(ctx context.Context, query string, maxTokens int) (returnedIDs []string, tokensUsed int, err error)
	SelectTool(ctx context.Context, query string) (string, error)
}

// Runner executes GoldenCases against an EvalBackend and produces an EvalReport.
type Runner struct {
	backend EvalBackend
}

// NewRunner creates an evaluation Runner.
func NewRunner(backend EvalBackend) *Runner {
	return &Runner{backend: backend}
}

// LoadGoldenDataset parses a JSON array of GoldenCase entries from path.
func LoadGoldenDataset(path string) ([]domevals.GoldenCase, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("evals: read dataset: %w", err)
	}
	var cases []domevals.GoldenCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		return nil, fmt.Errorf("evals: decode dataset: %w", err)
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("evals: dataset %s is empty", path)
	}
	return cases, nil
}

// Run evaluates all cases and checks thresholds.
func (r *Runner) Run(ctx context.Context, cases []domevals.GoldenCase, th domevals.EvalThresholds) (domevals.EvalReport, error) {
	if r.backend == nil {
		return domevals.EvalReport{}, fmt.Errorf("evals: nil backend")
	}
	results := make([]domevals.CaseResult, 0, len(cases))
	for _, c := range cases {
		searchIDs, err := r.backend.SearchIDs(ctx, c.Query)
		if err != nil {
			return domevals.EvalReport{}, fmt.Errorf("evals: search %s: %w", c.ID, err)
		}
		packIDs, used, err := r.backend.ContextPack(ctx, c.Query, c.MaxTokens)
		if err != nil {
			return domevals.EvalReport{}, fmt.Errorf("evals: pack %s: %w", c.ID, err)
		}
		tool, err := r.backend.SelectTool(ctx, c.Query)
		if err != nil {
			return domevals.EvalReport{}, fmt.Errorf("evals: tool %s: %w", c.ID, err)
		}
		results = append(results, domevals.CaseResult{
			ID:              c.ID,
			RecallAt5:       domevals.RecallAtK(searchIDs, c.ExpectedIDs, 5),
			MRR:             domevals.ReciprocalRank(searchIDs, c.ExpectedIDs),
			GroundingRate:   domevals.OntologyGroundingRate(packIDs, c.ExpectedRuleIDs),
			TokenEfficiency: domevals.TokenEfficiency(used, c.MaxTokens),
			ToolAccurate:    strings.TrimSpace(tool) == strings.TrimSpace(c.ExpectedTool),
			TokensUsed:      used,
		})
	}
	return domevals.EvaluateReport(results, th), nil
}
