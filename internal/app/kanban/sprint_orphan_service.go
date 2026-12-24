package kbapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// OrphanSprintID is the fixed sentinel sprint every workspace gets on demand
// (CD-SPRINT-ORPHAN-SENTINEL): kb_cards.sprint_id has no FK constraint today,
// so a sprint can vanish (confirmed: no DeleteSprint code path exists, yet 28
// distinct sprint IDs across workspaces no longer resolve) leaving cards
// silently pointing nowhere until something — like epic-adversarial-gate —
// happens to choke on the dangling reference. Reassigning orphans here makes
// them a simple query (sprint_id=SP-ORPHAN) instead of an accidental find.
const OrphanSprintID = "SP-ORPHAN"

// SprintOrphanService finds cards whose SprintID no longer resolves to a real
// sprint in the same workspace and reassigns them to OrphanSprintID.
type SprintOrphanService struct {
	cards   kanban.CardReader
	writer  kanban.CardWriter
	sprints kanban.SprintRepo
	clock   kanban.Clock
}

// NewSprintOrphanService wires a scan service bound to one workspace's repos
// (cards/sprints are already workspace-scoped by construction, same pattern
// as every other per-workspace service in this package).
func NewSprintOrphanService(cards kanban.CardReader, writer kanban.CardWriter, sprints kanban.SprintRepo, clock kanban.Clock) *SprintOrphanService {
	return &SprintOrphanService{cards: cards, writer: writer, sprints: sprints, clock: clock}
}

// ScanAndReassign lists every card (including Done/discarded — an orphan
// reference on an old card is exactly the case that broke epic-complete) and
// reassigns to OrphanSprintID any whose SprintID doesn't resolve. Idempotent:
// a card already on OrphanSprintID, or with no SprintID, is skipped; running
// twice in a row reassigns nothing the second time. Returns the IDs of the
// cards it reassigned.
func (s *SprintOrphanService) ScanAndReassign(ctx context.Context) ([]string, error) {
	cards, err := s.cards.ListCards(ctx, kanban.CardFilter{IncludeDone: true})
	if err != nil {
		return nil, fmt.Errorf("sprint-orphan: list cards: %w", err)
	}

	exists := map[string]bool{}
	orphan := map[string]bool{}
	sentinelEnsured := false
	var reassigned []string

	for _, c := range cards {
		if c.SprintID == "" || c.SprintID == OrphanSprintID || exists[c.SprintID] {
			continue
		}
		if !orphan[c.SprintID] {
			if _, err := s.sprints.GetSprint(ctx, c.SprintID); err == nil {
				exists[c.SprintID] = true
				continue
			} else if !errors.Is(err, kanban.ErrNotFound) {
				return reassigned, fmt.Errorf("sprint-orphan: get sprint %q: %w", c.SprintID, err)
			}
			orphan[c.SprintID] = true
		}

		if !sentinelEnsured {
			if err := s.ensureOrphanSprint(ctx); err != nil {
				return reassigned, err
			}
			sentinelEnsured = true
		}
		c.SprintID = OrphanSprintID
		if err := s.writer.SaveCard(ctx, c); err != nil {
			return reassigned, fmt.Errorf("sprint-orphan: save card %q: %w", c.ID, err)
		}
		reassigned = append(reassigned, c.ID)
	}
	return reassigned, nil
}

func (s *SprintOrphanService) ensureOrphanSprint(ctx context.Context) error {
	if _, err := s.sprints.GetSprint(ctx, OrphanSprintID); err == nil {
		return nil
	} else if !errors.Is(err, kanban.ErrNotFound) {
		return fmt.Errorf("sprint-orphan: check sentinel: %w", err)
	}
	sp, err := kanban.NewSprint(OrphanSprintID, "Orphan cards (sprint deleted)",
		"Sentinel sprint: cards here had a sprint_id pointing to a sprint that no longer exists (deleted outside the app — kb_cards.sprint_id has no FK). Triage per card: reassign to a real sprint, clear sprint_id, or leave if the card is already done.",
		0, s.clock.Now())
	if err != nil {
		return fmt.Errorf("sprint-orphan: new sentinel: %w", err)
	}
	return s.sprints.SaveSprint(ctx, sp)
}
