package kbapp

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// DecisionGateChecker blocks card review/done transitions when linked DDRs
// require review, activation, or re-review after edits.
type DecisionGateChecker interface {
	CheckCardDecisions(ctx context.Context, workspaceID, cardID string) ([]string, error)
}

func (s *CardService) checkDecisionGate(ctx context.Context, c kanban.Card) error {
	if s.ports.DecisionGate == nil {
		return nil
	}
	issues, err := s.ports.DecisionGate.CheckCardDecisions(ctx, s.workspace, c.ID)
	if err != nil {
		return fmt.Errorf("%w: decision gate check failed: %v", kanban.ErrInvalidTransition, err)
	}
	if len(issues) > 0 {
		return fmt.Errorf("%w: decision gate blocked transition: %s", kanban.ErrInvalidTransition, strings.Join(issues, "; "))
	}
	return nil
}
