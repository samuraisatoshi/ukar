package handoff

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Service exposes the handoff use cases over a Repository.
type Service struct{ repo Repository }

// NewService constructs a Service backed by repo.
func NewService(repo Repository) *Service { return &Service{repo: repo} }

// Generate creates a new HandoffDocument for sessionID with the given content.
// workspaceID is stored for workspace-scoped queries (e.g. LatestSummary).
// Returns an error if sessionID or content is empty.
func (s *Service) Generate(sessionID, workspaceID, content string) (GenerateResult, error) {
	if strings.TrimSpace(sessionID) == "" {
		return GenerateResult{}, fmt.Errorf("session_id is required")
	}
	if strings.TrimSpace(content) == "" {
		return GenerateResult{}, fmt.Errorf("content is required")
	}

	now := time.Now().UTC()
	id := fmt.Sprintf("%s-%d", SanitizeID(sessionID), now.UnixMilli())

	doc := HandoffDocument{
		ID:          id,
		SessionID:   sessionID,
		WorkspaceID: workspaceID,
		Content:     content,
		Summary:     buildSummary(content),
		CreatedAt:   now,
	}
	if err := s.repo.Save(doc); err != nil {
		return GenerateResult{}, fmt.Errorf("save handoff: %w", err)
	}

	return GenerateResult{
		ID:        id,
		SessionID: sessionID,
		CreatedAt: now,
		Message:   fmt.Sprintf("handoff document %q generated", id),
	}, nil
}

// Resume retrieves an existing HandoffDocument by id.
func (s *Service) Resume(id string) (ResumeResult, error) {
	if strings.TrimSpace(id) == "" {
		return ResumeResult{}, fmt.Errorf("id is required")
	}

	doc, err := s.repo.FindByID(id)
	if err != nil {
		return ResumeResult{}, fmt.Errorf("find handoff %q: %w", id, err)
	}

	return ResumeResult{ID: doc.ID, SessionID: doc.SessionID, Content: doc.Content, CreatedAt: doc.CreatedAt}, nil
}

// ResumeLatest retrieves the most recent handoff for workspaceID and returns its
// full content — the workspace-scoped counterpart of Resume. It relies on the
// repository's durable last-handoff pointer (with directory-scan fallback), so it
// works reliably after a memory clear without the caller knowing the handoff id.
// Returns ErrNotFound when no handoff exists for that workspace.
func (s *Service) ResumeLatest(workspaceID string) (ResumeResult, error) {
	if strings.TrimSpace(workspaceID) == "" {
		return ResumeResult{}, fmt.Errorf("workspace_id is required")
	}
	doc, err := s.repo.LatestByWorkspace(workspaceID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ResumeResult{}, ErrNotFound
		}
		return ResumeResult{}, fmt.Errorf("latest handoff for workspace %q: %w", workspaceID, err)
	}
	return ResumeResult{ID: doc.ID, SessionID: doc.SessionID, Content: doc.Content, CreatedAt: doc.CreatedAt}, nil
}

// LatestSummary returns the compact summary of the most recent handoff for workspaceID.
// Returns ErrNotFound when no handoffs exist for that workspace.
func (s *Service) LatestSummary(workspaceID string) (LatestSummaryResult, error) {
	if strings.TrimSpace(workspaceID) == "" {
		return LatestSummaryResult{}, fmt.Errorf("workspace_id is required")
	}
	doc, err := s.repo.LatestByWorkspace(workspaceID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return LatestSummaryResult{}, ErrNotFound
		}
		return LatestSummaryResult{}, fmt.Errorf("latest handoff for workspace %q: %w", workspaceID, err)
	}
	summary := doc.Summary
	if summary == "" {
		summary = buildSummary(doc.Content)
	}
	return LatestSummaryResult{
		HandoffID: doc.ID,
		SessionID: doc.SessionID,
		Summary:   summary,
		CreatedAt: doc.CreatedAt,
	}, nil
}

// buildSummary extracts a compact ~300-char summary from handoff content.
// Deterministic — no LLM call. Extracts first meaningful non-heading lines.
func buildSummary(content string) string {
	const maxChars = 300
	lines := strings.Split(content, "\n")
	var parts []string
	total := 0
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "```") {
			continue
		}
		n := utf8.RuneCountInString(line)
		if total+n > maxChars {
			remaining := maxChars - total
			if remaining > 10 {
				runes := []rune(line)
				parts = append(parts, string(runes[:remaining])+"…")
			}
			break
		}
		parts = append(parts, line)
		total += n + 3 // +3 for " · " separator
	}
	return strings.Join(parts, " · ")
}

// SanitizeID strips characters unsafe for filenames. It is exported so that
// infra implementations derive pointer/index filenames with identical rules.
func SanitizeID(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	return b.String()
}
