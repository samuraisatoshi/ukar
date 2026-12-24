package kbapp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// antithesisSystem instructs the model to attack the spec, not validate it —
// mirrors the manual protocol validated in CD-THESIS-ANTITHESIS-PILOT (3/3
// real trials genuine, 2026-08-11): an independent pass, given only the raw
// spec (title/description/AC), never the classifier's or verifier's own
// output, explicitly told to find the strongest case against it.
const antithesisSystem = `Você é um revisor adversarial. Sua tarefa é ATACAR a especificação abaixo, não validá-la. Assuma que ela pode estar errada, desatualizada ou mal escopada. Procure ativamente: premissas que podem já ter sido invalidadas por trabalho existente, alternativas de design que a spec não considerou, riscos concretos que a redação otimista esconde.

Se depois de investigar você não achar nada de real, diga isso explicitamente — um resultado nulo é válido, não invente objeção pra preencher espaço.

Responda APENAS em JSON, sem markdown, sem texto extra:
{"refuted": <bool>, "findings": ["<achado concreto>", ...], "confidence": <0.0-1.0>}
refuted = true somente se você achou um problema genuíno que mudaria a decisão real; findings = vazio quando refuted=false; confidence = sua certeza nos achados (ou na ausência deles).`

// AntithesisVerdict is the result of an adversarial second opinion on a
// card's spec, independent of (and blind to) the SddTlaEval classification
// and GroomingVerdict already computed in the same kanban.grooming-validate
// call.
type AntithesisVerdict struct {
	Refuted    bool     `json:"refuted"`
	Findings   []string `json:"findings"`
	Confidence float64  `json:"confidence"`
	// ParseFailed marks a technical/transport failure (unparseable response),
	// as opposed to a genuinely-scored verdict — never serialised to the wire.
	// Mirrors GroomingVerdict.ParseFailed (CD-775): a parse failure surfaces
	// as advisory, it must not be conflated with "found nothing".
	ParseFailed bool `json:"-"`
}

// AntithesisService runs the adversarial pass validated manually in
// CD-THESIS-ANTITHESIS-PILOT (3/3 real trials genuine — EP-SWARM-OPENCODE-BACKEND,
// EP-PTY-RUNNER-ZOMBIE-FIX, EP-A2A-REAL-EXECUTOR). It must receive ONLY the
// card's own fields — never the SddTlaEval or GroomingVerdict already
// computed in the same handler — so its verdict is a genuinely independent
// check, not an LLM agreeing with itself.
type AntithesisService struct {
	inference inference.LocalInference
}

// NewAntithesisService wires an AntithesisService.
func NewAntithesisService(inf inference.LocalInference) *AntithesisService {
	return &AntithesisService{inference: inf}
}

// Attack runs the adversarial pass over card and returns its verdict. Errors
// from the inference backend propagate (transport failure); an unparseable
// response is not an error — it is returned with ParseFailed=true so the
// caller can surface it as advisory rather than blocking.
func (s *AntithesisService) Attack(ctx context.Context, card kanban.Card) (AntithesisVerdict, error) {
	raw, err := s.inference.Complete(ctx, inference.CompletionRequest{
		System: antithesisSystem,
		Prompt: buildAntithesisPrompt(card),
	})
	if err != nil {
		return AntithesisVerdict{}, fmt.Errorf("antithesis attack: inference: %w", err)
	}
	return parseAntithesisVerdict(raw), nil
}

// buildAntithesisPrompt formats ONLY the card's own fields — no eval, no
// verdict, no signals from the other two LLM passes already run in the same
// handler call.
func buildAntithesisPrompt(card kanban.Card) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Title: %s\n", card.Title)
	fmt.Fprintf(&sb, "Description: %s\n", card.Description)
	sb.WriteString("Acceptance Criteria:\n")
	for i, ac := range card.Criteria {
		fmt.Fprintf(&sb, "  %d. %s\n", i+1, ac.Description)
	}
	return sb.String()
}

// parseAntithesisVerdict extracts the JSON verdict, tolerating markdown
// fences/preamble around the object. Unparseable output is flagged with
// ParseFailed rather than defaulting to refuted=false (which would silently
// mask a technical failure as "antithesis found nothing").
func parseAntithesisVerdict(raw string) AntithesisVerdict {
	s := strings.TrimSpace(raw)
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start < 0 || end <= start {
		return AntithesisVerdict{ParseFailed: true, Findings: []string{"antithesis verdict unparseable: " + s}}
	}
	var v AntithesisVerdict
	if err := json.Unmarshal([]byte(s[start:end+1]), &v); err != nil {
		return AntithesisVerdict{ParseFailed: true, Findings: []string{"antithesis verdict unparseable: " + s}}
	}
	return v
}
