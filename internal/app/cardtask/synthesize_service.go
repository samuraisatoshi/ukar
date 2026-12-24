// Package cardtask — SynthesizeService (RLM pattern): condenses N
// ValidationReports into a single IntegrationBrief before Integrate's fan-in,
// mirroring DispatchService's TaskContract isolation on the map side of the
// decompose→dispatch→validate→integrate pipeline.
package cardtask

import (
	"context"
	"fmt"
	"strings"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

const synthesisSystem = `Você é um assistente de integração de software. Analise os relatórios de validação de N CardTasks do mesmo Card. Identifique conflitos REAIS entre eles (critérios que se contradizem, retrabalho duplicado, dependências quebradas) — não invente conflitos triviais. Responda em português, de forma objetiva, exatamente no formato:

RESUMO:
<3-5 frases sobre o que foi entregue>

CONFLITOS:
<uma linha por conflito, formato "task_id: motivo", ou a palavra "nenhum">`

const synthesisPromptTpl = "Card: %s (%d tasks validados)\n\n%s"

// SynthesizeService condenses ValidationReports before integrate's fan-in.
type SynthesizeService struct {
	repo domain.CardTaskRepository
	llm  inference.LocalInference // nil disables LLM synthesis (fail-open)
}

// NewSynthesizeService constructs a SynthesizeService. llm may be nil —
// Synthesize then returns a brief with no summary/conflicts and
// ReadyToIntegrate=true, never blocking the caller.
func NewSynthesizeService(repo domain.CardTaskRepository, llm inference.LocalInference) *SynthesizeService {
	return &SynthesizeService{repo: repo, llm: llm}
}

// Synthesize reads every ValidationReport for cardID and returns a condensed
// IntegrationBrief. Returns domain.ErrNotAllValidated when any task has not
// yet reached validated/integrated — the same precondition as Integrate.
func (s *SynthesizeService) Synthesize(ctx context.Context, cardID string) (domain.IntegrationBrief, error) {
	if cardID == "" {
		return domain.IntegrationBrief{}, fmt.Errorf("synthesize: card_id required")
	}
	ok, err := s.repo.AllValidated(ctx, cardID)
	if err != nil {
		return domain.IntegrationBrief{}, fmt.Errorf("synthesize: check validated: %w", err)
	}
	if !ok {
		return domain.IntegrationBrief{}, domain.ErrNotAllValidated
	}
	tasks, err := s.repo.ListByCard(ctx, cardID)
	if err != nil {
		return domain.IntegrationBrief{}, fmt.Errorf("synthesize: list tasks: %w", err)
	}

	formatted, count := formatReports(tasks)
	if count == 0 || s.llm == nil {
		return domain.IntegrationBrief{CardID: cardID, TaskCount: count, ReadyToIntegrate: true}, nil
	}

	llmCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := s.llm.Complete(llmCtx, inference.CompletionRequest{
		System:    synthesisSystem,
		Prompt:    fmt.Sprintf(synthesisPromptTpl, cardID, count, formatted),
		MaxTokens: 700,
	})
	if err != nil || strings.TrimSpace(resp) == "" {
		// Fail-open: degrade to an un-synthesised brief rather than block integrate.
		return domain.IntegrationBrief{CardID: cardID, TaskCount: count, Summary: "(synthesis unavailable)", ReadyToIntegrate: true}, nil
	}

	summary, conflicts := parseSynthesis(resp)
	return domain.IntegrationBrief{
		CardID: cardID, TaskCount: count, Summary: summary,
		Conflicts: conflicts, ReadyToIntegrate: len(conflicts) == 0,
	}, nil
}

// formatReports concatenates every non-empty ValidationReport, tagged by task
// ID, and returns the count of tasks that had one.
func formatReports(tasks []domain.CardTask) (string, int) {
	var b strings.Builder
	n := 0
	for _, t := range tasks {
		if t.ValidationReport == "" {
			continue
		}
		fmt.Fprintf(&b, "### Task %s\n%s\n\n", t.ID, t.ValidationReport)
		n++
	}
	return b.String(), n
}

// parseSynthesis splits the LLM's response into a narrative summary and a
// "task_id: reason" conflicts list, using the RESUMO:/CONFLITOS: markers from
// synthesisSystem. Deterministic line-based parsing — no second LLM call, so
// latency stays bounded to the one Complete call above.
func parseSynthesis(resp string) (string, []domain.ConflictFlag) {
	lines := strings.Split(resp, "\n")
	var summary []string
	var conflicts []domain.ConflictFlag
	section := "summary"
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		switch {
		case strings.HasPrefix(upper, "RESUMO"):
			section = "summary"
			continue
		case strings.HasPrefix(upper, "CONFLITOS"):
			section = "conflicts"
			continue
		case trimmed == "":
			continue
		}
		switch section {
		case "summary":
			summary = append(summary, trimmed)
		case "conflicts":
			if strings.EqualFold(trimmed, "nenhum") || strings.EqualFold(trimmed, "none") {
				continue
			}
			taskID, reason, ok := strings.Cut(trimmed, ":")
			if !ok {
				continue
			}
			conflicts = append(conflicts, domain.ConflictFlag{
				TaskID: strings.TrimSpace(strings.TrimPrefix(taskID, "-")),
				Reason: strings.TrimSpace(reason),
			})
		}
	}
	return strings.Join(summary, " "), conflicts
}
