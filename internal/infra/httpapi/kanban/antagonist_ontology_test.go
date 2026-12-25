package kbhttp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type spyAntagonistInf struct {
	lastPrompt string
}

func (s *spyAntagonistInf) Complete(_ context.Context, req inference.CompletionRequest) (string, error) {
	s.lastPrompt = req.Prompt
	return `{"refuted":false,"findings":[],"confidence":0.9}`, nil
}

type spyOntoGatePort struct {
	ws      string
	symbols []string
	text    string
}

func (s *spyOntoGatePort) CheckCardCompleteness(context.Context, string, kanban.Card) ([]string, error) {
	return nil, nil
}
func (s *spyOntoGatePort) ClearCardDrift(context.Context, string, kanban.Card) (int, error) {
	return 0, nil
}
func (s *spyOntoGatePort) AntagonistContext(_ context.Context, ws string, symbols []string) (string, error) {
	s.ws = ws
	s.symbols = symbols
	return s.text, nil
}

func TestAntagonistHandler_EnrichesPromptWithOntologyConstraints(t *testing.T) {
	inf := &spyAntagonistInf{}
	onto := &spyOntoGatePort{text: "- [invariant] INV-WS-01: Strict workspace boundary"}
	h := NewAntagonistHandlersWithService(kbapp.NewAntagonistService(inf)).WithOntologyGate(onto)
	mux := http.NewServeMux()
	h.Register(mux)

	body := `{"problem_context":"Check ws","resolution_premise":"Enforce ws","produced_resolution":"diff","symbols":["pkg.Save"]}`
	req := httptest.NewRequest(http.MethodPost, "/tools/kanban.antagonist-challenge", bytes.NewBufferString(body))
	req.Header.Set("X-Ukar-Workspace", "ukar")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if onto.ws != "ukar" || len(onto.symbols) != 1 || onto.symbols[0] != "pkg.Save" {
		t.Fatalf("unexpected ontology call: ws=%q symbols=%v", onto.ws, onto.symbols)
	}
	if !strings.Contains(inf.lastPrompt, "INV-WS-01") {
		t.Fatalf("expected INV-WS-01 in prompt, got %s", inf.lastPrompt)
	}
}

func TestAntagonistHandler_RejectsWorkspaceMismatch(t *testing.T) {
	inf := &spyAntagonistInf{}
	onto := &spyOntoGatePort{text: "- [invariant] INV-WS-01"}
	h := NewAntagonistHandlersWithService(kbapp.NewAntagonistService(inf)).WithOntologyGate(onto)
	mux := http.NewServeMux()
	h.Register(mux)

	body := `{"problem_context":"Check ws","resolution_premise":"Enforce ws","produced_resolution":"diff","workspace_id":"other-ws","symbols":["pkg.Save"]}`
	req := httptest.NewRequest(http.MethodPost, "/tools/kanban.antagonist-challenge", bytes.NewBufferString(body))
	req.Header.Set("X-Ukar-Workspace", "ukar")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on mismatched workspace_id, got %d body=%s", rec.Code, rec.Body.String())
	}
}
