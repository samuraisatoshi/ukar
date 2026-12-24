// Package guidefactory — draft.go
// DraftGenerator is the SECOND stage of the Oracle guide-draft pipeline
// (EP-106 Wave 3, GF-T02): given a GroundingBundle produced by
// GroundingCollector, it asks a cloud LLM to write the guide markdown in the
// canonical oracle format, with the real Go/TS source embedded in the
// prompt as the only source of truth.
//
// Generate refuses to call the LLM at all when bundle.Found is false — two
// prior incidents in this project showed a guide fabricated from the
// model's memory is worse than no guide at all, so "no grounding, no draft"
// is enforced by construction, not by prompt instruction.
package guidefactory

import (
	"context"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// ErrNoGrounding is returned by Generate when bundle.Found is false — the
// GroundingCollector located neither a Go handler nor a TS registration for
// the tool, so there is no real code to anchor a draft to.
var ErrNoGrounding = errors.New("guidefactory: no grounding for tool")

// Draft is the generated oracle guide markdown for one tool, carrying the
// same provenance as the GroundingBundle it was built from so a human
// reviewer can check the draft against the real source.
type Draft struct {
	ToolName string
	Markdown string
	GoFile   string
	TSFile   string
	Model    string
}

// DraftGenerator drafts canonical-format oracle guides from grounded code
// evidence via an inference.LocalInference port — never a concrete backend
// package, so the composition root controls which model/provider answers.
type DraftGenerator struct {
	llm   inference.LocalInference
	model string
}

// NewDraftGenerator wires a generator against llm, pinned to model (recorded
// on every Draft for cost/quality tracking). The composition root decides
// which concrete backend and model llm actually points at.
func NewDraftGenerator(llm inference.LocalInference, model string) *DraftGenerator {
	return &DraftGenerator{llm: llm, model: model}
}

// Generate drafts a canonical oracle guide for bundle.ToolName. It returns
// ErrNoGrounding, without calling llm.Complete, when bundle.Found is false.
func (g *DraftGenerator) Generate(ctx context.Context, bundle GroundingBundle) (Draft, error) {
	if !bundle.Found {
		return Draft{}, fmt.Errorf("%w: %s", ErrNoGrounding, bundle.ToolName)
	}

	req := inference.CompletionRequest{
		System: draftSystemPrompt,
		Prompt: buildDraftPrompt(bundle),
		Model:  g.model,
	}

	markdown, err := g.llm.Complete(ctx, req)
	if err != nil {
		return Draft{}, fmt.Errorf("guidefactory: generate draft for %q: %w", bundle.ToolName, err)
	}

	return Draft{
		ToolName: bundle.ToolName,
		Markdown: markdown,
		GoFile:   bundle.GoFile,
		TSFile:   bundle.TSFile,
		Model:    g.model,
	}, nil
}

// draftSystemPrompt fixes the canonical oracle guide format (as observed in
// docs/oracle-guides/oracle-consult.md, EP-106 Wave 2) and the anti-
// hallucination rule that anchors every draft to the embedded source.
const draftSystemPrompt = `Você escreve guias oracle no formato canônico do projeto UKAR, usado pelo OracleChunker para indexação semântica.

FORMATO EXATO (siga sem desvios):

Frontmatter YAML no topo (sem "---" delimitando, o chunker tolera com ou sem):
title: "<nome da tool> — <descrição curta de uma linha>"
namespace: oracle
domain: tools
tags: [<palavras-chave relevantes>]
related_tools: [<nomes de tools relacionadas mencionadas no código, se houver>]
search_phrases:
  - <frase de busca em linguagem natural que um agent perdido digitaria>
  - <mais 2-4 frases variando o fraseado>

Depois do frontmatter, seções H2 usando EXATAMENTE o slug "<tool-slug>" (nome da tool com "." e "_" trocados por "-") como prefixo:
## <tool-slug>
(overview: o que a tool faz, uma explicação densa do comportamento real observado no código)

## <tool-slug>-parameters
(cada parâmetro com nome, tipo, obrigatório/opcional, e o que acontece se faltar — extraído do código, nunca inventado)

## <tool-slug>-example
(um ou mais exemplos de chamada real com curl ou payload, e a resposta esperada, coerente com o código)

## <tool-slug>-errors
(erros reais que o código produz: condição, código HTTP/status, mensagem)

## <tool-slug>-antipatterns
(usos errados comuns e por que estão errados, deriváveis do comportamento real do código)

A ordem das seções pode variar, mas os sufixos -parameters/-example/-errors/-antipatterns são um CONTRATO que o resto do pipeline oracle já sabe parsear — nunca renomeie ou omita o sufixo.

REGRA INEGOCIÁVEL: baseie-se SOMENTE no código-fonte real fornecido no prompt do usuário (Go e/ou TypeScript). NUNCA invente comportamento, parâmetro, valor de retorno, código de erro ou exemplo que não esteja literalmente presente ou diretamente derivável desse código. Se o código não deixar claro algo, omita — não complete com suposição. Um guia incompleto é aceitável; um guia com informação fabricada não é. Cite os arquivos de proveniência fornecidos (Go/TS) como comentário no final, mas não os inclua como seção do guia.

Responda APENAS com o markdown do guia, sem explicações adicionais, sem blocos de código cercando o markdown inteiro.`

// buildDraftPrompt embeds the real Go/TS source and their file paths so the
// LLM has no reason to fall back on memory — provenance is cited so the
// draft's citation matches exactly what a human reviewer can go re-read.
func buildDraftPrompt(bundle GroundingBundle) string {
	var sb []byte
	sb = fmt.Appendf(sb, "Tool: %s\n\n", bundle.ToolName)

	if bundle.GoFile != "" {
		sb = fmt.Appendf(sb, "=== Código Go real (proveniência: %s) ===\n%s\n\n", bundle.GoFile, bundle.GoSource)
	}
	if bundle.TSFile != "" {
		sb = fmt.Appendf(sb, "=== Código TypeScript real (proveniência: %s) ===\n%s\n\n", bundle.TSFile, bundle.TSSource)
	}

	sb = fmt.Appendf(sb, "Escreva o guia oracle canônico para a tool %q baseado SOMENTE no código acima. Não invente nada que não esteja neste código.", bundle.ToolName)

	return string(sb)
}
