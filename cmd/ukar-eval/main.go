package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	evalapp "github.com/samuraisatoshi/ukar/internal/app/evals"
	domevals "github.com/samuraisatoshi/ukar/internal/domain/evals"
)

type selfCheckBackend struct {
	byQuery map[string]domevals.GoldenCase
}

func (s selfCheckBackend) SearchIDs(_ context.Context, q string) ([]string, error) {
	return s.byQuery[q].ExpectedIDs, nil
}
func (s selfCheckBackend) ContextPack(_ context.Context, q string, maxTokens int) ([]string, int, error) {
	c := s.byQuery[q]
	return c.ExpectedRuleIDs, maxTokens / 2, nil
}
func (s selfCheckBackend) SelectTool(_ context.Context, q string) (string, error) {
	return s.byQuery[q].ExpectedTool, nil
}

func main() {
	dsPath := flag.String("dataset", "testdata/evals/ontology_golden.json", "path to golden JSON dataset")
	flag.Parse()

	cases, err := evalapp.LoadGoldenDataset(*dsPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "eval gate error: %v\n", err)
		os.Exit(2)
	}
	byQuery := make(map[string]domevals.GoldenCase, len(cases))
	for _, c := range cases {
		byQuery[c.Query] = c
	}
	rep, err := evalapp.NewRunner(selfCheckBackend{byQuery: byQuery}).Run(context.Background(), cases, domevals.DefaultThresholds())
	if err != nil {
		fmt.Fprintf(os.Stderr, "eval gate failed: %v\n", err)
		os.Exit(2)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(rep)
	if !rep.Passed {
		os.Exit(1)
	}
}
