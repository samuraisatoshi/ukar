package kbapp_test

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
)

func TestTaskHintGenerator_ParsesHints(t *testing.T) {
	t.Parallel()
	llmResp := `[
		{"name": "ac_completeness_evaluator", "type": "class", "rationale": "Evaluates ACs against minimum required."},
		{"name": "complexity_profile_domain", "type": "aggregate", "rationale": "Holds the 6-dimension risk profile."}
	]`
	gen := kbapp.NewTaskHintGenerator(&stubInference{response: llmResp})
	card := stubCard()
	profile := kanban.ComplexityProfile{Concurrency: kanban.DimensionHigh}

	hints := gen.Generate(context.Background(), card, profile)

	if len(hints) != 2 {
		t.Fatalf("want 2 hints, got %d", len(hints))
	}
	if hints[0].Name != "ac_completeness_evaluator" {
		t.Errorf("hints[0].Name = %q, want ac_completeness_evaluator", hints[0].Name)
	}
	if hints[1].Type != "aggregate" {
		t.Errorf("hints[1].Type = %q, want aggregate", hints[1].Type)
	}
}

func TestTaskHintGenerator_InferenceFails_ReturnsNil(t *testing.T) {
	t.Parallel()
	gen := kbapp.NewTaskHintGenerator(nil)

	hints := gen.Generate(context.Background(), stubCard(), kanban.ComplexityProfile{})

	if hints != nil {
		t.Errorf("want nil for nil inference, got %v", hints)
	}
}

func TestTaskHintGenerator_UnparsableResponse_ReturnsNil(t *testing.T) {
	t.Parallel()
	gen := kbapp.NewTaskHintGenerator(&stubInference{response: "not json at all"})

	hints := gen.Generate(context.Background(), stubCard(), kanban.ComplexityProfile{})

	if hints != nil {
		t.Errorf("want nil for unparsable response, got %v", hints)
	}
}

func TestTaskHintGenerator_EmptyArray_ReturnsEmptySlice(t *testing.T) {
	t.Parallel()
	gen := kbapp.NewTaskHintGenerator(&stubInference{response: `[]`})

	hints := gen.Generate(context.Background(), stubCard(), kanban.ComplexityProfile{})

	if len(hints) != 0 {
		t.Errorf("want empty slice, got %v", hints)
	}
}
