package kanbanintel

import (
	"context"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// capturingCompleter records the last prompt it received and returns a fixed,
// high-confidence completion so groomWithReflection never retries.
type capturingCompleter struct {
	lastPrompt string
}

func (c *capturingCompleter) Complete(_ context.Context, req inference.CompletionRequest) (string, error) {
	c.lastPrompt = req.Prompt
	return "PROBLEM: p | SOLUTION: s | BOUNDARIES: b | AC1: a1 | AC2: a2 | AC3: a3 | CONFIDENCE: 0.95", nil
}

// TestAutoGroom_WithoutElicitedDecisions_PromptUnchanged is the compatibility
// regression for CD-GRILL-ME-TO-SPEC-HANDOFF: an empty elicitedDecisions must
// produce the exact same prompt AutoGroom always built, so every existing
// caller that omits the new field sees identical behavior.
func TestAutoGroom_WithoutElicitedDecisions_PromptUnchanged(t *testing.T) {
	c := &capturingCompleter{}
	s := NewKanbanIntelService(c)

	if _, err := s.AutoGroom(context.Background(), "Title", "Desc", "Epic", "", ""); err != nil {
		t.Fatalf("AutoGroom: %v", err)
	}

	want := "Card: Title\nDescription: Desc\nEpic context: Epic\nGenerate spec."
	if c.lastPrompt != want {
		t.Errorf("prompt = %q, want %q (no ELICITED DECISIONS block when empty)", c.lastPrompt, want)
	}
	if strings.Contains(c.lastPrompt, "ELICITED DECISIONS") {
		t.Error("prompt contains ELICITED DECISIONS block when elicitedDecisions was empty")
	}
}

// TestAutoGroom_WithElicitedDecisions_AppendsBlock confirms the decision log
// (e.g. from /grill-me-ukar) is appended verbatim as free-form context — no
// parsing, same treatment as title/description/epicContext.
func TestAutoGroom_WithElicitedDecisions_AppendsBlock(t *testing.T) {
	c := &capturingCompleter{}
	s := NewKanbanIntelService(c)

	log := "UI STATES: loading spinner — decided in round 1\nPENDENTE:\n- a11y — sem resposta"
	if _, err := s.AutoGroom(context.Background(), "Title", "Desc", "Epic", "", log); err != nil {
		t.Fatalf("AutoGroom: %v", err)
	}

	if !strings.Contains(c.lastPrompt, "ELICITED DECISIONS") {
		t.Error("prompt missing ELICITED DECISIONS marker when elicitedDecisions was non-empty")
	}
	if !strings.Contains(c.lastPrompt, log) {
		t.Error("prompt does not contain the decision log verbatim")
	}
}

// TestGroomSystem_InstructsFormalizeNotInvent guards the conditional
// instruction added to the shared system prompt (CT-GRILLME-SPEC-T02).
func TestGroomSystem_InstructsFormalizeNotInvent(t *testing.T) {
	if !strings.Contains(groomSystem, "ELICITED DECISIONS") {
		t.Error("groomSystem does not mention ELICITED DECISIONS — formalize-not-invent instruction missing")
	}
}
