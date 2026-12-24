package kbapp

import (
	"context"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func (s *CardService) emitCardOntology(ctx context.Context, c kanban.Card) {
	if s.ports.Ontology == nil {
		return
	}
	ws := c.WorkspaceID
	if ws == "" {
		ws = s.workspace
	}
	if ws == "" {
		return
	}
	s.ports.Ontology.EmitCardOntology(ctx, ws, c)
}

func (s *CardService) emitCardOntologyByID(ctx context.Context, id string) {
	if s.ports.Ontology == nil {
		return
	}
	if c, err := s.ports.Reader.GetCard(ctx, id); err == nil {
		s.emitCardOntology(ctx, c)
	}
}

func (s *CardService) emitCriterionOntology(ctx context.Context, cardID, description string) {
	if s.ports.Ontology == nil || s.workspace == "" {
		return
	}
	if ruleID := strings.TrimSpace(kanban.ExtractRuleTagFromCriterion(description)); ruleID != "" {
		s.ports.Ontology.EmitCriterionRule(ctx, s.workspace, cardID, ruleID)
	}
}
