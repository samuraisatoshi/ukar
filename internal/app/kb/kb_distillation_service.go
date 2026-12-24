package kbapp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
)


// KBDraftCreator is the minimal port needed to persist a KB draft.
type KBDraftCreator interface {
	Add(ctx context.Context, e kb.KBEntry) (kb.KBEntry, error)
}

// DistillationDraft is included in the card-close response when distillation succeeds.
type DistillationDraft struct {
	KBEntryID           string `json:"kb_entry_id"`
	Status              string `json:"status"`
	ProblemPreview      string `json:"problem_preview"`
	FailedAttemptsCount int    `json:"failed_attempts_count"`
	ReviewURL           string `json:"review_url"`
}

// KBDistillationService extracts structured learning from vault scope docs
// on card close and persists it as a KB draft for human review.
type KBDistillationService struct {
	llm      inference.LocalInference
	vaultDir string
	kbDraft  KBDraftCreator
}

// NewKBDistillationService constructs the service. All args are required.
func NewKBDistillationService(llm inference.LocalInference, vaultDir string, kbDraft KBDraftCreator) *KBDistillationService {
	return &KBDistillationService{llm: llm, vaultDir: vaultDir, kbDraft: kbDraft}
}

// distillJSON is the expected LLM output shape.
type distillJSON struct {
	Problem           string             `json:"problem"`
	Context           string             `json:"context"`
	CounterConditions string             `json:"counter_conditions"`
	FailedAttempts    []kb.FailedAttempt `json:"failed_attempts"`
	Solution          string             `json:"solution"`
}

const distillSystem = `You are a knowledge-extraction assistant. Extract structured learning from a software development scope document. Return ONLY valid JSON — no markdown fences, no explanation.`

const distillPromptTpl = `Extract the structured learning from this scope doc for card %s.

Return JSON with these exact fields:
- "problem": the central problem this card solved (1-2 sentences)
- "context": conditions under which this solution applies
- "counter_conditions": situations where this solution does NOT apply
- "failed_attempts": array [{attempt, reason_tried, why_failed, taught_us}] — only documented failures; empty array [] if none
- "solution": what worked and why

Scope doc:
%s`

// Distill locates the vault scope doc for cardID, calls the LLM to extract
// structured learning, and persists it as a KB draft. Returns (nil, nil) when
// no scope doc is found. LLM or parse failures return a non-nil error —
// callers should log and skip the distillation without aborting card close.
func (s *KBDistillationService) Distill(ctx context.Context, cardID, workspaceID string) (*DistillationDraft, error) {
	pattern := filepath.Join(s.vaultDir, "12-Scope-Docs", cardID+"-*.md")
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return nil, nil
	}
	raw, err := os.ReadFile(matches[0])
	if err != nil {
		return nil, fmt.Errorf("kb_distillation: read scope doc %s: %w", matches[0], err)
	}

	llmCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := s.llm.Complete(llmCtx, inference.CompletionRequest{
		System:    distillSystem,
		Prompt:    fmt.Sprintf(distillPromptTpl, cardID, string(raw)),
		MaxTokens: 800,
	})
	if err != nil {
		return nil, fmt.Errorf("kb_distillation: llm: %w", err)
	}

	jsonStr := strings.TrimSpace(resp)
	jsonStr = strings.TrimPrefix(jsonStr, "```json")
	jsonStr = strings.TrimPrefix(jsonStr, "```")
	jsonStr = strings.TrimSuffix(jsonStr, "```")
	jsonStr = strings.TrimSpace(jsonStr)

	var d distillJSON
	if err := json.Unmarshal([]byte(jsonStr), &d); err != nil {
		slog.Debug("kb_distillation: json parse failed", "card_id", cardID, "raw_output", jsonStr)
		return nil, fmt.Errorf("kb_distillation: parse: %w", err)
	}


	entry, err := kb.NewKBEntry(workspaceID, d.Problem, nil, d.Solution, d.Context, "", nil)
	if err != nil {
		return nil, fmt.Errorf("kb_distillation: new entry: %w", err)
	}
	entry.CounterConditions = d.CounterConditions
	entry.FailedAttempts = d.FailedAttempts
	entry.Confidence = 0.70
	entry.CardID = cardID

	stored, err := s.kbDraft.Add(ctx, entry)
	if err != nil {
		return nil, fmt.Errorf("kb_distillation: persist: %w", err)
	}

	return &DistillationDraft{
		KBEntryID:           stored.ID,
		Status:              string(stored.Status),
		ProblemPreview:      distillExcerpt(d.Problem, 120),
		FailedAttemptsCount: len(d.FailedAttempts),
		ReviewURL:           "workspace_kb-get id=" + stored.ID,
	}, nil
}

func distillExcerpt(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "..."
}
