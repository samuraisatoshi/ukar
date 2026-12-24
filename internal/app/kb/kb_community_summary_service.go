package kbapp


import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/memory"
)


const defaultCommunitySummaryThreshold = 3

const summarySystem = `Você é um assistente de síntese de aprendizados de engenharia de software. Gere um summary narrativo coerente em português. NÃO faça lista. Conecte os temas. Identifique padrões. 3-5 parágrafos.`

const summaryPromptTpl = `Sprint: %s

Aprendizados capturados (%d entries):
%s

Gere um summary narrativo que: (1) identifica o problema central do sprint, (2) conecta padrões entre os aprendizados, (3) registra decisões de design chave, (4) aponta o que evitar.`

// CommunitySummaryDraft is included in sprint-close response when summary is generated.
type CommunitySummaryDraft struct {
	KBEntryID    string `json:"kb_entry_id"`
	Status       string `json:"status"`
	Preview      string `json:"preview"` // first 200 chars
	EntriesCount int    `json:"entries_count"`
}

// KBCommunitySummaryService generates narrative sprint summaries via LLM.
type KBCommunitySummaryService struct {
	llm       inference.LocalInference
	kbDraft   KBDraftCreator
	links     memory.SemanticLinkWriter
	threshold int
}

// NewKBCommunitySummaryService constructs the service.
func NewKBCommunitySummaryService(llm inference.LocalInference, kbDraft KBDraftCreator, links memory.SemanticLinkWriter, threshold int) *KBCommunitySummaryService {
	if threshold <= 0 {
		threshold = defaultCommunitySummaryThreshold
	}
	return &KBCommunitySummaryService{llm: llm, kbDraft: kbDraft, links: links, threshold: threshold}
}

// ShouldGenerate reports whether the entry count meets the threshold.
func (s *KBCommunitySummaryService) ShouldGenerate(entryCount int) bool {
	return entryCount >= s.threshold
}

// Generate calls the LLM, creates a KB draft, and wires SYNTHESIZES links.
// Returns nil without error when entryCount < threshold or LLM fails (fail-open).
func (s *KBCommunitySummaryService) Generate(ctx context.Context, sprintID, workspaceID string, entries []KBRef) (*CommunitySummaryDraft, error) {
	if len(entries) < s.threshold {
		return nil, nil
	}

	formatted := formatEntries(entries)
	prompt := fmt.Sprintf(summaryPromptTpl, sprintID, len(entries), formatted)

	llmCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := s.llm.Complete(llmCtx, inference.CompletionRequest{
		System:    summarySystem,
		Prompt:    prompt,
		MaxTokens: 1000,
	})
	if err != nil {
		return nil, fmt.Errorf("kb_community_summary: llm: %w", err)
	}
	resp = strings.TrimSpace(resp)
	if resp == "" {
		return nil, fmt.Errorf("kb_community_summary: empty response")
	}

	// Create KB draft.
	problem := fmt.Sprintf("Sprint %s — community learning summary", sprintID)
	entry, err := kb.NewKBEntry(workspaceID, problem, nil, resp, "Sprint-level synthesis", "", nil)
	if err != nil {
		return nil, fmt.Errorf("kb_community_summary: new entry: %w", err)
	}
	entry.Confidence = 0.70
	entry.SprintID = sprintID

	stored, err := s.kbDraft.Add(ctx, entry)
	if err != nil {
		return nil, fmt.Errorf("kb_community_summary: persist: %w", err)
	}

	// Create SYNTHESIZES links.
	if s.links != nil {
		for _, ref := range entries {
			link := &memory.SemanticLink{
				ID:          uuid.NewString(),
				WorkspaceID: workspaceID,
				SourceType:  "kb_entry",
				SourceID:    stored.ID,
				TargetType:  "kb_entry",
				TargetID:    ref.ID,
				Kind:        "SYNTHESIZES",
				Weight:      1.0,
				CreatedAt:   time.Now().UTC(),
			}
			_ = s.links.Save(ctx, link)
		}
	}

	preview := resp
	if runes := []rune(preview); len(runes) > 200 {
		preview = string(runes[:200]) + "..."
	}
	return &CommunitySummaryDraft{
		KBEntryID:    stored.ID,
		Status:       string(stored.Status),
		Preview:      preview,
		EntriesCount: len(entries),
	}, nil
}

func formatEntries(entries []KBRef) string {
	var sb strings.Builder
	for i, e := range entries {
		fmt.Fprintf(&sb, "%d. %s (confidence: %.2f)\n", i+1, e.Title, e.Confidence)
	}
	return sb.String()
}


