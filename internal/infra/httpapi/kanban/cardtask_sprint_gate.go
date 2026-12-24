package kbhttp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// cardRequiresSatisfiesCriteria reports whether card is an emergent addition
// to an already-locked (active) sprint (CD-KANBAN-CREATION-GATE) -- the one
// case where a cardtask created under it must declare which acceptance
// criterion it advances. Fails open (false) when sprints isn't wired, the
// card has no sprint, or the sprint lookup errors -- cardtask creation must
// never hard-fail on a governance side-lookup. Shared by cardtask.create
// (CD-CARDTASK-SPRINT-FREEZE-GAP) and cardtask.decompose
// (kanbanCardAdapter.requiresSatisfiesCriteria in cardtask_decompose.go).
func cardRequiresSatisfiesCriteria(ctx context.Context, sprints kanban.SprintRepo, card kanban.Card) bool {
	if sprints == nil || card.SprintID == "" || card.Origin != kanban.OriginEmergent {
		return false
	}
	sp, err := sprints.GetSprint(ctx, card.SprintID)
	if err != nil {
		return false
	}
	return sp.Status == kanban.SprintActive
}

// hasValidCriterionIndex reports whether at least one of idxs is a valid
// index into a slice of n acceptance criteria. Mirrors
// app/cardtask.hasValidCriterionIndex; duplicated at this small size to avoid
// an http-layer -> app-layer dependency for one bounds check.
func hasValidCriterionIndex(idxs []int, n int) bool {
	for _, idx := range idxs {
		if idx >= 0 && idx < n {
			return true
		}
	}
	return false
}
