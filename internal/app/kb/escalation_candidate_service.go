package kbapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/memory"
)

// EscalationCandidate is one published KB entry that passes the
// workspace.kb-oracle-escalate gate but has not been escalated yet.
type EscalationCandidate struct {
	KBID         string
	Problem      string
	Confidence   float32
	SuccessCount int
}

// EscalationCandidateService surfaces KB entries ready for promotion to an
// oracle guide (CD-KB-ORACLE-AUTOESCALATE). It NEVER escalates on its own —
// workspace.kb-oracle-escalate (kb_oracle_escalate.go) remains the only path
// that writes a guide, preserving the human-approval step the original
// design deliberately built in.
type EscalationCandidateService struct {
	entries kb.KBRepository
	links   memory.SemanticLinkReader
}

// NewEscalationCandidateService wires an EscalationCandidateService.
func NewEscalationCandidateService(entries kb.KBRepository, links memory.SemanticLinkReader) *EscalationCandidateService {
	return &EscalationCandidateService{entries: entries, links: links}
}

// Scan lists published KB entries in workspaceID that pass
// KBEntry.PassesOracleEscalationGate and do not already carry an
// ESCALATED_TO semantic link — the exact link kb_oracle_escalate.go creates
// on a successful escalation, reused here (not re-derived) as the
// already-escalated marker.
func (s *EscalationCandidateService) Scan(ctx context.Context, workspaceID string) ([]EscalationCandidate, error) {
	entries, err := s.entries.List(ctx, workspaceID, kb.KBPublished, nil)
	if err != nil {
		return nil, fmt.Errorf("escalation-candidate: list kb entries: %w", err)
	}

	out := make([]EscalationCandidate, 0, len(entries))
	for _, e := range entries {
		if !e.PassesOracleEscalationGate() {
			continue
		}
		escalated, err := s.alreadyEscalated(ctx, workspaceID, e.ID)
		if err != nil {
			return nil, err
		}
		if escalated {
			continue
		}
		out = append(out, EscalationCandidate{
			KBID: e.ID, Problem: e.Problem, Confidence: e.Confidence, SuccessCount: e.SuccessCount,
		})
	}
	return out, nil
}

func (s *EscalationCandidateService) alreadyEscalated(ctx context.Context, workspaceID, kbID string) (bool, error) {
	links, err := s.links.ListBySource(ctx, workspaceID, "kb_entry", kbID)
	if err != nil {
		return false, fmt.Errorf("escalation-candidate: list links for %q: %w", kbID, err)
	}
	for _, l := range links {
		if l.Kind == "ESCALATED_TO" {
			return true, nil
		}
	}
	return false, nil
}
