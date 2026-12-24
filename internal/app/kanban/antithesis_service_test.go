package kbapp_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// spyInference records the exact request it received, so tests can assert the
// antithesis prompt carries only the card's own fields.
type spyInference struct {
	response string
	err      error
	lastReq  inference.CompletionRequest
}

func (s *spyInference) Complete(_ context.Context, req inference.CompletionRequest) (string, error) {
	s.lastReq = req
	if s.err != nil {
		return "", s.err
	}
	return s.response, nil
}

func TestAntithesisService_Attack_ParsesRefutedVerdict(t *testing.T) {
	spy := &spyInference{response: `{"refuted":true,"findings":["found a stale premise"],"confidence":0.9}`}
	svc := kbapp.NewAntithesisService(spy)

	got, err := svc.Attack(context.Background(), stubCard())
	if err != nil {
		t.Fatalf("Attack: %v", err)
	}
	if !got.Refuted || got.Confidence != 0.9 || len(got.Findings) != 1 {
		t.Errorf("unexpected verdict: %+v", got)
	}
	if got.ParseFailed {
		t.Error("well-formed JSON must not set ParseFailed")
	}
}

func TestAntithesisService_Attack_NullResultIsValid(t *testing.T) {
	spy := &spyInference{response: `{"refuted":false,"findings":[],"confidence":0.85}`}
	svc := kbapp.NewAntithesisService(spy)

	got, err := svc.Attack(context.Background(), stubCard())
	if err != nil {
		t.Fatalf("Attack: %v", err)
	}
	if got.Refuted || len(got.Findings) != 0 {
		t.Errorf("a null result (nothing found) must be preserved as-is, got %+v", got)
	}
}

func TestAntithesisService_Attack_UnparseableResponseFlagsParseFailed_NotRefutedFalse(t *testing.T) {
	spy := &spyInference{response: "not json at all"}
	svc := kbapp.NewAntithesisService(spy)

	got, err := svc.Attack(context.Background(), stubCard())
	if err != nil {
		t.Fatalf("Attack: %v", err)
	}
	if !got.ParseFailed {
		t.Error("unparseable response must set ParseFailed — a transport/format failure must never silently look like refuted=false")
	}
}

func TestAntithesisService_Attack_PropagatesInferenceError(t *testing.T) {
	spy := &spyInference{err: errors.New("ollama unreachable")}
	svc := kbapp.NewAntithesisService(spy)

	_, err := svc.Attack(context.Background(), stubCard())
	if err == nil {
		t.Fatal("expected inference error to propagate")
	}
}

// TestAntithesisService_Attack_PromptCarriesOnlyCardFields proves the
// independence contract: the prompt sent to the LLM never contains SDD/TLA
// classifier vocabulary or grooming-verdict vocabulary — only the card's own
// title/description/criteria, so the antithesis is a genuinely blind pass.
func TestAntithesisService_Attack_PromptCarriesOnlyCardFields(t *testing.T) {
	spy := &spyInference{response: `{"refuted":false,"findings":[],"confidence":0.7}`}
	svc := kbapp.NewAntithesisService(spy)

	card := stubCard()
	if _, err := svc.Attack(context.Background(), card); err != nil {
		t.Fatalf("Attack: %v", err)
	}

	prompt := spy.lastReq.Prompt
	if !strings.Contains(prompt, card.Title) || !strings.Contains(prompt, card.Description) {
		t.Errorf("prompt must contain the card's own title/description, got: %s", prompt)
	}
	for _, leaked := range []string{"requires_sdd_tla", "complexity_profile", "confidence threshold", "GroomingVerdict"} {
		if strings.Contains(prompt, leaked) {
			t.Errorf("prompt leaked classifier/verdict vocabulary %q — antithesis must never see the other two passes' output: %s", leaked, prompt)
		}
	}
}
