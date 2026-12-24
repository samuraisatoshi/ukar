package kbapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// CardTaskCheckerPort reports whether a card has at least one cardtask.
// See: vault://12-Scope-Docs/CD-889-doing-gate-adapters.md
type CardTaskCheckerPort interface {
	HasTasks(ctx context.Context, cardID string) (bool, error)
}

// checkCardTasksExist enforces the doing pre-condition: at least one cardtask
// must exist before a card can start. Port nil or error → skip (backward-compat).
func (s *CardService) checkCardTasksExist(ctx context.Context, c kanban.Card) error {
	if s.ports.CardTaskChecker == nil {
		return nil
	}
	has, err := s.ports.CardTaskChecker.HasTasks(ctx, c.ID)
	if err != nil {
		return nil // non-blocking: adapter unavailable
	}
	if !has {
		return kanban.ErrNoCardTasks
	}
	return nil
}
