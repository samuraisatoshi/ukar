
package vaultcompress

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/app/vaultops"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// judgeSystemPrompt instructs the S2 model: condense without losing
// decision/risk/rationale meaning; default to "keep" whenever uncertain —
// vault-ssot-policy treats narrative as precious and never silently
// destroyed.
const judgeSystemPrompt = `Você é um revisor técnico que decide se uma seção narrativa de um documento de escopo (decisão, risco, racional) pode ser condensada sem perda de informação essencial.

Responda APENAS com um objeto JSON, sem markdown, sem texto extra, no formato exato:
{"action": "compress" ou "keep", "condensed": "texto condensado (obrigatório se action=compress, vazio se keep)", "rationale": "uma frase justificando a decisão"}

Regras:
- "compress": a seção pode ser reescrita de forma mais curta SEM perder nenhuma decisão, risco ou racional mencionado.
- "keep": use sempre que houver qualquer dúvida sobre perda de informação, nuance ou contexto importante — o padrão seguro é manter.
- O campo "condensed" nunca pode omitir uma decisão, risco ou justificativa presente no original.`

// JudgeVerdict is the S2 LLM judge's decision for one narrative section.
type JudgeVerdict struct {
	Action    string `json:"action"`
	Condensed string `json:"condensed"`
	Rationale string `json:"rationale"`
}

// NarrativeJudger judges a single narrative section. A distinct interface
// (implemented by NarrativeJudge) so the job manager can be tested with a
// fake instead of a real LLM call.
type NarrativeJudger interface {
	Judge(ctx context.Context, sec vaultops.NarrativeSection) (JudgeVerdict, error)
}

// NarrativeJudge is the S2 stage of vault_compress: it asks an LLM whether a
// narrative section (one vaultops' S1 guardrail always skips) can be
// condensed without losing its decision/risk/rationale content. It calls
// inference.LocalInference.Complete exactly as vault.compress-folder's
// existing summarizer does (internal/infra/httpapi/vault/vaultcompress.go) —
// the ollama gateway already resolves Ollama Cloud routing and usage-limit
// fallback internally (internal/infra/ollama), so NarrativeJudge never
// reimplements any of that.
type NarrativeJudge struct {
	llm inference.LocalInference
}

// NewNarrativeJudge builds a NarrativeJudge backed by llm — typically
// ollama.NewReasoningInference(client), whose default model
// ("gpt-oss:20b-cloud") is this stage's judge model.
func NewNarrativeJudge(llm inference.LocalInference) *NarrativeJudge {
	return &NarrativeJudge{llm: llm}
}

var _ NarrativeJudger = (*NarrativeJudge)(nil)

// Judge asks the LLM to decide compress/keep for sec, retrying once on
// invalid JSON output before defaulting to "keep" — the same "na dúvida,
// keep" principle enforced at the code boundary, not just in the prompt.
// Judge itself never returns a non-nil error: any failure (LLM error,
// invalid JSON after retry, a nonsensical or incomplete verdict) resolves to
// a safe JudgeVerdict{Action: "keep"} instead, so callers never need special
// error handling to stay safe.
func (j *NarrativeJudge) Judge(ctx context.Context, sec vaultops.NarrativeSection) (JudgeVerdict, error) {
	prompt := fmt.Sprintf("Seção (heading: %q):\n\n%s", sec.Heading, sec.Text)

	verdict, err := j.complete(ctx, prompt)
	if err != nil {
		verdict, err = j.complete(ctx, prompt+"\n\nATENÇÃO: sua resposta anterior não era um JSON válido. Responda apenas com o objeto JSON pedido, sem markdown.")
	}
	if err != nil {
		return JudgeVerdict{Action: "keep", Rationale: "judge output invalid after retry, defaulting to keep: " + err.Error()}, nil
	}
	if verdict.Action != "compress" && verdict.Action != "keep" {
		return JudgeVerdict{Action: "keep", Rationale: "judge returned an unrecognised action, defaulting to keep"}, nil
	}
	if verdict.Action == "compress" && strings.TrimSpace(verdict.Condensed) == "" {
		return JudgeVerdict{Action: "keep", Rationale: "judge said compress but returned no condensed text, defaulting to keep"}, nil
	}
	return verdict, nil
}

func (j *NarrativeJudge) complete(ctx context.Context, prompt string) (JudgeVerdict, error) {
	raw, err := j.llm.Complete(ctx, inference.CompletionRequest{System: judgeSystemPrompt, Prompt: prompt})
	if err != nil {
		return JudgeVerdict{}, err
	}
	return parseVerdict(raw)
}

// parseVerdict extracts the {action, condensed, rationale} JSON object from
// raw, tolerating a markdown code-fence wrapper (```json ... ```) that local
// models commonly add despite the prompt instructing otherwise.
func parseVerdict(raw string) (JudgeVerdict, error) {
	body := strings.TrimSpace(raw)
	body = strings.TrimPrefix(body, "```json")
	body = strings.TrimPrefix(body, "```")
	body = strings.TrimSuffix(body, "```")
	body = strings.TrimSpace(body)

	var v JudgeVerdict
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		return JudgeVerdict{}, fmt.Errorf("vaultcompress: invalid judge JSON: %w", err)
	}
	return v, nil
}

