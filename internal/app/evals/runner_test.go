package evals

import (
	"context"
	"path/filepath"
	"testing"

	domevals "github.com/samuraisatoshi/ukar/internal/domain/evals"
)

type goldenEchoBackend struct {
	cases map[string]domevals.GoldenCase
}

func (g goldenEchoBackend) SearchIDs(_ context.Context, q string) ([]string, error) {
	c := g.cases[q]
	return c.ExpectedIDs, nil
}
func (g goldenEchoBackend) ContextPack(_ context.Context, q string, maxTokens int) ([]string, int, error) {
	c := g.cases[q]
	return c.ExpectedRuleIDs, maxTokens / 2, nil
}
func (g goldenEchoBackend) SelectTool(_ context.Context, q string) (string, error) {
	return g.cases[q].ExpectedTool, nil
}

func TestRunner_LoadsGoldenDatasetAndEvaluates(t *testing.T) {
	dsPath := filepath.Join("..", "..", "..", "testdata", "evals", "ontology_golden.json")
	cases, err := LoadGoldenDataset(dsPath)
	if err != nil {
		t.Fatalf("LoadGoldenDataset: %v", err)
	}
	if len(cases) < 10 {
		t.Fatalf("expected at least 10 golden cases, got %d", len(cases))
	}
	byQuery := make(map[string]domevals.GoldenCase, len(cases))
	for _, c := range cases {
		byQuery[c.Query] = c
	}
	rep, err := NewRunner(goldenEchoBackend{cases: byQuery}).Run(context.Background(), cases, domevals.DefaultThresholds())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !rep.Passed || rep.AvgRecallAt5 != 1.0 || rep.ToolAccuracy != 1.0 {
		t.Fatalf("expected perfect echo pass, got %+v", rep)
	}
}
