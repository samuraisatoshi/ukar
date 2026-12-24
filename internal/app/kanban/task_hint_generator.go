package kbapp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

const taskHintSystem = `You are a DDD task decomposer. Given a card's title, description, acceptance criteria, and complexity profile, suggest a minimal list of cardtask units.

Output ONLY a valid JSON array with no markdown, no preamble:
[
  {"name": "<snake_case_module_name>", "type": "<aggregate|class|interface>", "rationale": "<one sentence>"},
  ...
]

Rules:
- name must be snake_case and describe the DDD unit (e.g. "ac_completeness_evaluator")
- type: use "aggregate" for domain root objects, "class" for services/evaluators, "interface" for ports/adapters
- rationale: one sentence linking the unit to a specific AC or risk dimension
- Return 2-5 hints. Fewer is better. No duplicates.
- Do NOT create tasks for tests, commits, or documentation.`

// TaskHintGenerator suggests cardtask units from card ACs and complexity
// profile using a local LLM. Hints are advisory only — no task is created.
type TaskHintGenerator struct {
	inference inference.LocalInference
}

// NewTaskHintGenerator wires a generator. inference may be nil (noopCompleter
// is acceptable); Generate will return an empty slice in that case.
func NewTaskHintGenerator(inf inference.LocalInference) *TaskHintGenerator {
	return &TaskHintGenerator{inference: inf}
}

// Generate calls the LLM and returns suggested TaskHints. On any error
// (inference unavailable, parse failure) it returns an empty slice so the
// caller's response is never blocked by hint generation.
func (g *TaskHintGenerator) Generate(ctx context.Context, card kanban.Card, profile kanban.ComplexityProfile) []kanban.TaskHint {
	if g.inference == nil {
		return nil
	}
	raw, err := g.inference.Complete(ctx, inference.CompletionRequest{
		System:    taskHintSystem,
		Prompt:    buildHintPrompt(card, profile),
		MaxTokens: 512,
	})
	if err != nil {
		return nil
	}
	hints, err := parseHints(raw)
	if err != nil {
		return nil
	}
	return hints
}

func buildHintPrompt(card kanban.Card, profile kanban.ComplexityProfile) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Title: %s\n", card.Title)
	fmt.Fprintf(&sb, "Description: %s\n", card.Description)
	sb.WriteString("Acceptance Criteria:\n")
	for i, ac := range card.Criteria {
		fmt.Fprintf(&sb, "  %d. %s\n", i+1, ac.Description)
	}
	fmt.Fprintf(&sb, "Complexity: concurrency=%s state_machine=%s distribution=%s security=%s data_integrity=%s algorithmic=%s\n",
		profile.Concurrency, profile.StateMachine, profile.Distribution,
		profile.Security, profile.DataIntegrity, profile.Algorithmic)
	return sb.String()
}

func parseHints(raw string) ([]kanban.TaskHint, error) {
	s := strings.TrimSpace(raw)
	start := strings.Index(s, "[")
	end := strings.LastIndex(s, "]")
	if start < 0 || end <= start {
		return nil, fmt.Errorf("no JSON array found")
	}
	var hints []kanban.TaskHint
	if err := json.Unmarshal([]byte(s[start:end+1]), &hints); err != nil {
		return nil, err
	}
	return hints, nil
}
