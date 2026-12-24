// Package oracledigest generates short, single-dense-paragraph summaries of
// existing Oracle guide sections via a local LLM, for agent-facing retrieval
// (oracle_consult/rag_oracle-search). It never touches the source guide --
// EP-ORACLE-WEBUI-FACADE already made the rich, human-facing prose (bullets
// and tables included) the live source for the webui facade, and rewriting
// it would destroy that richness for no benefit to a human reader. The
// digest is a separate, additional artifact aimed at a different consumer
// (CD-ORACLE-DIGEST-GENERATOR).
package oracledigest

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// digestSystemPrompt instructs the model to compress, never invent. Oracle
// guides are governance/behavior documentation; a hallucinated parameter or
// error code in a digest would be worse than no digest at all.
const digestSystemPrompt = `Você resume documentação técnica para consumo por agentes de IA, não por humanos.
Regras estritas:
- Comprima o texto dado em UM único parágrafo denso, sem bullets, sem tabelas, sem títulos.
- NUNCA invente fatos, parâmetros, códigos de erro ou nomes de tools que não estejam no texto original.
- Preserve nomes de tools, parâmetros e códigos de erro literalmente, sem parafrasear.
- Corte apenas exemplos, repetições e explicações redundantes.
- Responda apenas com o parágrafo, sem comentários nem introdução.`

// DigestService compresses an Oracle guide section's body into a short, dense
// paragraph via a local LLM (inference.LocalInference -- any backend, not
// just Ollama, per the existing domain port).
type DigestService struct {
	llm inference.LocalInference
}

// NewDigestService builds a DigestService backed by llm.
func NewDigestService(llm inference.LocalInference) *DigestService {
	return &DigestService{llm: llm}
}

// Generate returns a single-paragraph digest of sectionBody. Returns
// inference.ErrEmptyInput when sectionBody is blank, and propagates any
// error from the underlying LocalInference unchanged (no masking/fallback --
// a failed digest must surface as a failure, never as fabricated content).
func (s *DigestService) Generate(ctx context.Context, sectionBody string) (string, error) {
	body := strings.TrimSpace(sectionBody)
	if body == "" {
		return "", inference.ErrEmptyInput
	}
	out, err := s.llm.Complete(ctx, inference.CompletionRequest{
		System: digestSystemPrompt,
		Prompt: body,
	})
	if err != nil {
		return "", fmt.Errorf("oracledigest: generate: %w", err)
	}
	digest := strings.TrimSpace(out)
	if digest == "" {
		return "", fmt.Errorf("oracledigest: generate: model returned empty digest")
	}
	return digest, nil
}
