package kbapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// DependenciesDone is the exported form of checkDependenciesDone, for reuse
// outside this package (CD-KANBAN-NEXT-WORK: the next-work frontier query
// needs the same Card.DependsOn resolution CardService.Move already enforces,
// without duplicating the graph walk).
func (s *CardService) DependenciesDone(ctx context.Context, c kanban.Card) error {
	return s.checkDependenciesDone(ctx, c)
}

// SprintDependenciesClosed is the exported form of checkSprintDependenciesClosed,
// for reuse outside this package (CD-KANBAN-NEXT-WORK).
func (s *CardService) SprintDependenciesClosed(ctx context.Context, c kanban.Card) error {
	return s.checkSprintDependenciesClosed(ctx, c)
}
