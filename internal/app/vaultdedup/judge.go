package vaultdedup

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// Judge resolves a needs-judgment DedupProposal (Engine.Propose could not
// structurally confirm it) into a final verdict. Implemented by LLMJudge;
// tests inject a fake.
type Judge interface {
	JudgePair(ctx context.Context, proposal DedupProposal) (JudgeVerdict, error)
}

// JudgeVerdict is the outcome of judging one DedupProposal.
type JudgeVerdict struct {
	Action    Action
	Rationale string
	// Escalated is true when the triage model deferred to the (costlier)
	// judge model instead of deciding itself.
	Escalated bool
}

// LLMJudge resolves needs-judgment pairs via a two-tier LLM pipeline: triage
// (a cheap/fast model) handles the easy majority; only pairs triage cannot
// confidently resolve escalate to judge (a stronger, costlier model). Both
// depend only on inference.LocalInference (domain port) — DIP, the same
// shape as ragapp's dependency on inference.Embedder. Cloud-to-local
// fallback on quota is entirely the gateway's job (ForModel/Complete in
// internal/infra/ollama) — never reimplemented here.
type LLMJudge struct {
	triage inference.LocalInference
	judge  inference.LocalInference
}

// NewLLMJudge constructs an LLMJudge. Both models are required.
func NewLLMJudge(triage, judge inference.LocalInference) *LLMJudge {
	return &LLMJudge{triage: triage, judge: judge}
}

var _ Judge = (*LLMJudge)(nil)

// mandatoryJudgeRules are the 3 rules CT-DEDUPFIX-3 requires in BOTH the
// triage and judge system prompts, verbatim in the prompt text itself (see
// TestJudgePrompts_ContainTheThreeMandatoryRules) — not just implied by
// example. Production evidence (job a63dab6a): 2302 merges via
// llm_judgment carried rationale like "abordam aspectos semelhantes"
// (topics are similar/related) — similarity of SUBJECT is not the same as
// duplication of CONTENT, and the LLM stage had no explicit rule telling it
// so. A second recurring failure mode: 00-Index.md (a navigation/summary
// doc) merged against every child it lists, because an index's text
// necessarily overlaps with each child's topic.
const mandatoryJudgeRules = `REGRAS OBRIGATÓRIAS:
1. "merge" ou "drop" só se os dois documentos contiverem SUBSTANCIALMENTE A MESMA informação — mesmo conteúdo, redação equivalente. Documentos que apenas abordam temas semelhantes, relacionados ou complementares NÃO são duplicata: nesse caso a resposta é "keep", mesmo que os assuntos pareçam muito próximos.
2. Um índice, sumário ou documento de navegação NUNCA é duplicata de um documento-filho que ele referencia ou lista — responda sempre "keep" nesse caso, mesmo que o índice cite o mesmo tópico do filho.
3. Na dúvida, responda "keep" — nunca escolha merge ou drop apenas porque os assuntos parecem relacionados ou porque não há certeza suficiente.`

const (
	triageSystemPrompt = `Você é um triador rápido de possíveis duplicatas de documentos no vault de conhecimento de um projeto de software.

` + mandatoryJudgeRules + `

Responda APENAS com um objeto JSON no formato {"action":"keep|merge|drop","rationale":"...","escalate":true|false}. action="keep" significa que os dois documentos devem permanecer como estão (não são duplicata); "merge" significa que contêm substancialmente a mesma informação e deveriam ser fundidos; "drop" significa que um dos dois é redundante (mesma informação) e pode ser removido. Se você tiver certeza da decisão, escalate=false. Se o caso for ambíguo ou exigir mais contexto do que o trecho fornecido, escalate=true — mas preencha action/rationale mesmo assim, respeitando a regra 3 (na dúvida, action="keep").`

	judgeSystemPrompt = `Você é o juiz final de deduplicação de documentos do vault de conhecimento de um projeto de software.

` + mandatoryJudgeRules + `

Responda APENAS com um objeto JSON no formato {"action":"keep|merge|drop","rationale":"..."}.`

	retryInstruction = "\n\nATENÇÃO: sua resposta anterior não era um JSON válido. Responda SOMENTE com o objeto JSON pedido, sem markdown, sem texto extra."
)

// JudgePair runs the two-tier pipeline for one proposal. Both stages are
// invoked through inference.LocalInference.Complete, which already retries
// once locally on an Ollama Cloud usage-limit error — JudgePair never
// reimplements that fallback, it only retries on an INVALID JSON response
// (AC2: 1 retry per model call).
func (j *LLMJudge) JudgePair(ctx context.Context, p DedupProposal) (JudgeVerdict, error) {
	prompt := buildJudgePrompt(p)

	tv, triageErr := completeAndParse(ctx, j.triage, triageSystemPrompt, prompt)
	if triageErr == nil && !tv.Escalate {
		return JudgeVerdict{Action: Action(tv.Action), Rationale: tv.Rationale}, nil
	}

	jv, judgeErr := completeAndParse(ctx, j.judge, judgeSystemPrompt, prompt)
	if judgeErr != nil {
		if triageErr != nil {
			return JudgeVerdict{}, fmt.Errorf("vaultdedup: triage failed (%v) and judge failed: %w", triageErr, judgeErr)
		}
		return JudgeVerdict{}, fmt.Errorf("vaultdedup: judge failed: %w", judgeErr)
	}
	return JudgeVerdict{Action: Action(jv.Action), Rationale: jv.Rationale, Escalated: true}, nil
}

func buildJudgePrompt(p DedupProposal) string {
	return fmt.Sprintf(
		"Par candidato a duplicata no vault (needs_judgment):\ndoc_a: %s\ndoc_b: %s\nscore_embedding: %.3f\nsecoes_coincidentes: %d pares avaliados\n\n--- trecho de doc_a ---\n%s\n\n--- trecho de doc_b ---\n%s\n\nDecida: keep, merge ou drop.",
		p.DocA, p.DocB, p.ScoreEmbedding, len(p.SecoesCoincidentes), p.SeedExcerpt, p.CandidateExcerpt,
	)
}

// llmVerdictJSON is the wire shape both triage and judge models are asked to
// return. Escalate is only meaningful for the triage response; the judge
// prompt's JSON schema omits it entirely (default false, always decisive).
type llmVerdictJSON struct {
	Action    string `json:"action"`
	Rationale string `json:"rationale"`
	Escalate  bool   `json:"escalate,omitempty"`
}

// jsonObjectRE extracts the first {...} object from a model response that
// may wrap it in markdown fences or leading/trailing prose.
var jsonObjectRE = regexp.MustCompile(`(?s)\{.*\}`)

func parseVerdictJSON(raw string) (llmVerdictJSON, error) {
	candidate := raw
	if m := jsonObjectRE.FindString(raw); m != "" {
		candidate = m
	}
	var v llmVerdictJSON
	if err := json.Unmarshal([]byte(candidate), &v); err != nil {
		return llmVerdictJSON{}, fmt.Errorf("vaultdedup: invalid judge JSON: %w", err)
	}
	switch Action(v.Action) {
	case ActionKeep, ActionMerge, ActionDrop:
	default:
		return llmVerdictJSON{}, fmt.Errorf("vaultdedup: invalid action %q", v.Action)
	}
	return v, nil
}

// completeAndParse calls model.Complete and parses the JSON verdict, retrying
// ONCE with a stricter instruction if the first response was not valid JSON
// (AC2). Returns the second attempt's error if that also fails.
func completeAndParse(ctx context.Context, model inference.LocalInference, systemPrompt, prompt string) (llmVerdictJSON, error) {
	out, err := model.Complete(ctx, inference.CompletionRequest{System: systemPrompt, Prompt: prompt})
	if err != nil {
		return llmVerdictJSON{}, fmt.Errorf("vaultdedup: llm complete: %w", err)
	}
	if v, perr := parseVerdictJSON(out); perr == nil {
		return v, nil
	}

	out2, err2 := model.Complete(ctx, inference.CompletionRequest{System: systemPrompt, Prompt: prompt + retryInstruction})
	if err2 != nil {
		return llmVerdictJSON{}, fmt.Errorf("vaultdedup: llm complete retry: %w", err2)
	}
	v2, perr2 := parseVerdictJSON(out2)
	if perr2 != nil {
		return llmVerdictJSON{}, fmt.Errorf("vaultdedup: llm returned invalid json twice: %w", perr2)
	}
	return v2, nil
}
