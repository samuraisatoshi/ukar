// Package cardtask — NextWorkService (CD-KANBAN-NEXT-WORK): the unblocked
// frontier of the dependency graph, at CardTask granularity, so named
// teammates pull the next safe unit of work instead of picking freely from
// the whole board.
package cardtask

import (
	"context"
	"fmt"
	"sort"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// DependencyGate supplies the Card/Sprint dependency checks NextWorkService
// needs, satisfied structurally by *kbapp.CardService (CardService.DependenciesDone/
// SprintDependenciesClosed) — a narrow interface here instead of a concrete
// cross-app-package type keeps this package's port surface minimal and testable.
type DependencyGate interface {
	DependenciesDone(ctx context.Context, c kanban.Card) error
	SprintDependenciesClosed(ctx context.Context, c kanban.Card) error
}

// priorityRank orders kanban.Priority from most to least urgent for
// deterministic sorting (CD-KANBAN-NEXT-WORK): critical > high > medium > low.
var priorityRank = map[kanban.Priority]int{
	kanban.PriorityCritical: 0,
	kanban.PriorityHigh:     1,
	kanban.PriorityMedium:   2,
	kanban.PriorityLow:      3,
}

// NextWorkItem is one entry in the unblocked frontier: a dispatch-ready
// CardTask plus the parent Card fields needed to explain why it was selected.
type NextWorkItem struct {
	Task         domain.CardTask `json:"task"`
	CardPriority kanban.Priority `json:"card_priority"`
}

// NextWorkService computes the unblocked frontier — CardTasks in status
// ready whose parent Card is workable (ready/doing), whose Card/Sprint
// predecessors are resolved, and whose own Contract.Dependencies are
// validated — capped to the doing column's remaining WIP capacity. Read-only:
// it never mutates a Card or CardTask.
type NextWorkService struct {
	tasks     domain.CardTaskRepository
	cards     kanban.CardReader
	board     kanban.BoardRepo
	gate      DependencyGate
	workspace string
}

// NewNextWorkService constructs the service scoped to workspace. gate
// supplies the Card/Sprint dependency checks already enforced by
// CardService.Move (T01, CD-SPRINT-VALUE-BINDING) — reused here, not
// duplicated.
func NewNextWorkService(tasks domain.CardTaskRepository, cards kanban.CardReader, board kanban.BoardRepo, gate DependencyGate, workspace string) *NextWorkService {
	return &NextWorkService{tasks: tasks, cards: cards, board: board, gate: gate, workspace: workspace}
}

// NextWork returns the unblocked frontier, ordered by parent Card.Priority
// descending (critical first), then Card.ID ascending, then
// CardTask.CreatedAt ascending — never map/arbitrary order. When agentName is
// non-empty, only cards unassigned (Agent == "") or already assigned to
// agentName are considered; an empty agentName applies no such filter. The
// result is truncated to the doing column's remaining WIP capacity (0 slots
// free returns an empty, non-error result).
func (s *NextWorkService) NextWork(ctx context.Context, agentName string) ([]NextWorkItem, error) {
	ready, err := s.tasks.ListByStatus(ctx, domain.StatusReady)
	if err != nil {
		return nil, fmt.Errorf("next-work: list ready tasks: %w", err)
	}

	var items []NextWorkItem
	cardCache := map[string]kanban.Card{}
	for _, t := range ready {
		c, ok := cardCache[t.CardID]
		if !ok {
			var gerr error
			c, gerr = s.cards.GetCard(ctx, t.CardID)
			if gerr != nil {
				continue // dangling parent (deleted/reassigned) — not actionable, skip
			}
			cardCache[t.CardID] = c
		}
		if c.Status != kanban.StatusReady && c.Status != kanban.StatusDoing {
			continue
		}
		if agentName != "" && c.Agent != "" && c.Agent != agentName {
			continue
		}
		if err := s.gate.DependenciesDone(ctx, c); err != nil {
			continue
		}
		if err := s.gate.SprintDependenciesClosed(ctx, c); err != nil {
			continue
		}
		if err := checkTaskDependenciesValidated(ctx, s.tasks, t); err != nil {
			continue
		}
		items = append(items, NextWorkItem{Task: t, CardPriority: c.Priority})
	}

	sort.SliceStable(items, func(i, j int) bool {
		pi, pj := priorityRank[items[i].CardPriority], priorityRank[items[j].CardPriority]
		if pi != pj {
			return pi < pj
		}
		if items[i].Task.CardID != items[j].Task.CardID {
			return items[i].Task.CardID < items[j].Task.CardID
		}
		return items[i].Task.CreatedAt.Before(items[j].Task.CreatedAt)
	})

	limit, err := s.doingCapacity(ctx)
	if err != nil {
		return nil, fmt.Errorf("next-work: doing capacity: %w", err)
	}
	if limit >= 0 && len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

// doingCapacity returns the number of additional cards the doing column can
// accept, mirroring CardService.checkWIP's board lookup. -1 means unlimited.
func (s *NextWorkService) doingCapacity(ctx context.Context) (int, error) {
	if s.board == nil {
		return -1, nil
	}
	board, err := s.board.GetBoard(ctx, s.workspace)
	if err != nil {
		return 0, err
	}
	col, ok := board.ColumnFor(kanban.StatusDoing)
	if !ok || col.Limit.Unlimited() {
		return -1, nil
	}
	count, err := s.board.CountInColumn(ctx, kanban.StatusDoing)
	if err != nil {
		return 0, err
	}
	remaining := int(col.Limit) - count
	if remaining < 0 {
		remaining = 0
	}
	return remaining, nil
}
