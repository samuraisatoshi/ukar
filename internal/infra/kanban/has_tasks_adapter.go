// Package kbinfra provides concrete adapters for kanban application ports.
package kbinfra

import (
	"context"

	cardtask "github.com/samuraisatoshi/ukar/internal/infra/cardtask"
)

// HasTasksAdapter implements kbapp.CardTaskCheckerPort via PgCardTaskRepository.
// See: vault://12-Scope-Docs/CD-889-doing-gate-adapters.md
type HasTasksAdapter struct {
	repo *cardtask.PgCardTaskRepository
}

// NewHasTasksAdapter wraps a PgCardTaskRepository as a CardTaskCheckerPort.
func NewHasTasksAdapter(repo *cardtask.PgCardTaskRepository) *HasTasksAdapter {
	return &HasTasksAdapter{repo: repo}
}

// HasTasks returns true when at least one cardtask exists for the card.
func (a *HasTasksAdapter) HasTasks(ctx context.Context, cardID string) (bool, error) {
	tasks, err := a.repo.ListByCard(ctx, cardID)
	if err != nil {
		return false, err
	}
	return len(tasks) > 0, nil
}
